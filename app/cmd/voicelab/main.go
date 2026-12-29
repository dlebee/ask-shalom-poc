// Voice Lab: speak once, and see side by side what four speech engines hear.
// A throwaway for choosing one; build it with cmd/voicelab/build.sh. Recordings stay on this Mac.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/dlebee/ask-shalom-poc/app/internal/localvoice"
	"github.com/dlebee/ask-shalom-poc/shalom/cli"
)

//go:embed lab.html
var page []byte

// A result is what one engine made of one recording.
type result struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Error string `json:"error,omitempty"`
	Ms    int64  `json:"ms"`
	Steps []word `json:"steps"`
	Wrong int    `json:"wrong"`
	Done  bool   `json:"done"`
}

type take struct {
	ID      string    `json:"id"`
	Card    string    `json:"card"` // "" is free talk
	Raw     bool      `json:"raw"`
	Hints   bool      `json:"hints"`
	Secs    float64   `json:"secs"`
	Truth   string    `json:"truth"`
	Words   int       `json:"words"`
	Results []*result `json:"results"`
}

func (t *take) score() {
	t.Words = len(words(t.Truth))
	for _, r := range t.Results {
		r.Steps, r.Wrong = nil, 0
		if r.Done && r.Error == "" && t.Words > 0 {
			r.Steps, r.Wrong, _ = compare(t.Truth, r.Text)
		}
	}
}

type lab struct {
	codex   bool // installed on this Mac
	dir     string
	real    string // the app's folder
	engines []engine
	open    func(raw bool) localvoice.Source
	player  localvoice.Player // nil: the speakers

	mu      sync.Mutex
	takes   []*take // oldest first
	now     *take
	stop    context.CancelFunc
	level   float64
	since   time.Time
	busy    bool
	problem string
	once    sync.Once
	live    *live
	brains  brains
}

func (l *lab) save(t *take) {
	b, _ := json.MarshalIndent(t, "", " ")
	if err := os.WriteFile(filepath.Join(l.dir, "takes", t.ID+".json"), b, 0o600); err != nil {
		log.Print(err)
	}
}

func (l *lab) load() {
	fs, _ := filepath.Glob(filepath.Join(l.dir, "takes", "*.json"))
	slices.Sort(fs)
	for _, f := range fs {
		var t take
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &t) == nil && t.ID != "" {
			t.score()
			l.takes = append(l.takes, &t)
		}
	}
}

func (l *lab) start(card, truth string, raw, hints bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.now != nil || l.busy || l.live != nil && l.live.On {
		return errors.New("still busy with the last one")
	}
	ctx, cancel := context.WithCancel(context.Background())
	l.now = &take{ID: time.Now().Format("20060102-150405"), Card: card, Truth: truth, Raw: raw, Hints: hints}
	l.stop, l.level, l.since, l.problem = cancel, 0, time.Time{}, ""
	go l.record(ctx, l.now)
	return nil
}

const longest = 90 * time.Second

func (l *lab) record(ctx context.Context, t *take) {
	fail := func(err error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.stop()
		l.now, l.busy, l.problem = nil, false, strings.ReplaceAll(err.Error(), "for Ask Shalom", "for Shalom Voice Lab")
	}
	in, err := l.open(t.Raw).Open(ctx)
	if err != nil {
		fail(err)
		return
	}
	var audio []float32
	for f := range in {
		if audio == nil { // only now does it really hear
			l.mu.Lock()
			l.since = time.Now()
			l.mu.Unlock()
		}
		audio = append(audio, f...)
		var sum float64
		for _, s := range f {
			sum += float64(s) * float64(s)
		}
		l.mu.Lock()
		l.level = max(l.level*0.8, math.Sqrt(sum/float64(len(f))))
		l.mu.Unlock()
		if len(audio) > int(longest.Seconds())*localvoice.Rate {
			l.stop()
		}
	}
	t.Secs = float64(len(audio)) / localvoice.Rate
	path := filepath.Join(l.dir, "takes", t.ID+".wav")
	if err := os.WriteFile(path, localvoice.WAV(audio), 0o600); err != nil {
		fail(err)
		return
	}
	l.mu.Lock()
	for _, e := range l.engines {
		t.Results = append(t.Results, &result{ID: e.ID})
	}
	l.takes, l.now, l.busy = append(l.takes, t), nil, true
	l.mu.Unlock()
	done := func(r *result, text string, err error, took time.Duration) {
		l.mu.Lock()
		defer l.mu.Unlock()
		r.Text, r.Ms, r.Done = text, took.Milliseconds(), true
		if err != nil {
			r.Error = err.Error()
		}
		t.score()
	}
	for i, e := range l.engines { // one at a time, so the times are fair
		at := time.Now()
		text, err := e.text(path, audio, t.Hints)
		done(t.Results[i], text, err, time.Since(at))
	}
	l.mu.Lock()
	l.busy = false
	l.save(t)
	l.mu.Unlock()
}

func (l *lab) find(id string) *take {
	for _, t := range l.takes {
		if t.ID == id {
			return t
		}
	}
	return nil
}

var takeID = regexp.MustCompile(`^\d{8}-\d{6}$`)

func (l *lab) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	answer := func(v any, err error) {
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			v = map[string]string{"error": err.Error()}
		}
		_ = json.NewEncoder(w).Encode(v)
	}
	q := r.URL.Query()
	id := q.Get("id")
	switch r.URL.Path {
	case "/", "/index.html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
	case "/state":
		l.once.Do(func() { log.Print("the page is up") })
		type info struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Note string `json:"note"`
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		es := []info{}
		for _, e := range l.engines {
			es = append(es, info{e.ID, e.Name, e.Note})
		}
		secs := 0.0
		if l.now != nil && !l.since.IsZero() {
			secs = time.Since(l.since).Seconds()
		}
		answer(map[string]any{"engines": es, "takes": l.takes, "recording": l.now != nil, "ready": secs > 0, "secs": secs, "level": l.level, "busy": l.busy, "problem": l.problem, "live": l.live.show(), "codex": l.codex, "brains": l.brains.list()}, nil)
	case "/start":
		answer("ok", l.start(q.Get("card"), q.Get("truth"), q.Get("raw") == "1", q.Get("hints") == "1"))
	case "/stop":
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.now != nil {
			l.stop()
		}
		answer("ok", nil)
	case "/live/start":
		answer("ok", l.startLive(q.Get("stt"), q.Get("ai"), q.Get("speak") == "1", q.Get("only") == "1", q.Get("wake") == "1"))
	case "/live/connect":
		offer, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil || l.live == nil {
			answer(nil, errors.Join(errors.New("no conversation"), err))
			return
		}
		answer(l.live.connect(string(offer)))
	case "/log": // from the page
		log.Printf("page: %.500s", q.Get("text"))
		answer("ok", nil)
	case "/live/sound":
		v := l.live
		if v == nil {
			answer(nil, errors.New("no conversation"))
			return
		}
		v.mu.Lock()
		p := v.phone
		v.mu.Unlock()
		if p == nil {
			answer(nil, errors.New("not ready yet"))
			return
		}
		v.up() // the page asks once the call is connected
		if q.Get("loud") == "1" {
			v.set(func() { v.loud = time.Now() })
		}
		n, err := strconv.Atoi(q.Get("from"))
		if err != nil {
			n = -1
		}
		answer(p.from(r.Context(), n), nil)
	case "/live/stop":
		l.mu.Lock()
		v := l.live
		l.mu.Unlock()
		if v != nil {
			v.end()
		}
		answer("ok", nil)
	case "/live/truth":
		answer("ok", l.live.truth(q.Get("id"), q.Get("text")))
	case "/truth", "/claude", "/delete":
		l.mu.Lock()
		defer l.mu.Unlock()
		t := l.find(id)
		if t == nil || l.busy {
			answer(nil, errors.New("no such recording, or still busy"))
			return
		}
		switch r.URL.Path {
		case "/truth":
			t.Truth = strings.TrimSpace(q.Get("text"))
		case "/claude":
			t.Results = slices.DeleteFunc(t.Results, func(r *result) bool { return r.ID == "claude" })
			if s := strings.TrimSpace(q.Get("text")); s != "" {
				t.Results = append(t.Results, &result{ID: "claude", Text: s, Done: true})
			}
		case "/delete":
			l.takes = slices.DeleteFunc(l.takes, func(x *take) bool { return x == t })
			p := filepath.Join(l.dir, "takes", t.ID)
			answer("ok", errors.Join(os.Remove(p+".wav"), os.Remove(p+".json")))
			return
		}
		t.score()
		l.save(t)
		answer("ok", nil)
	case "/wav":
		if !takeID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		b, err := os.ReadFile(filepath.Join(l.dir, "takes", id+".wav"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(b)
	default:
		http.NotFound(w, r)
	}
}

// player stands in for the microphone in tests: files in turn, one per recording.
func player(files []string) func(bool) localvoice.Source {
	n := 0
	return func(bool) localvoice.Source {
		f := files[n%len(files)]
		n++
		return localvoice.FileSource{Paths: []string{f}}
	}
}

func main() {
	serve := flag.String("serve", "", "serve the page on this address instead of opening a window, for tests")
	files := flag.String("files", "", "WAV files (16 kHz mono), comma separated, instead of the microphone")
	stt := flag.String("stt", "", "the speech model picked at first, for tests")
	dir := flag.String("dir", "", "where recordings go")
	owner := flag.String("owner", "", "the folder with the owner's voice, instead of Ask Shalom's, for tests")
	flag.Parse()
	conf, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	home, real := filepath.Join(conf, "Ask Shalom Voice Lab"), filepath.Join(conf, "Ask Shalom")
	if *dir == "" {
		*dir = home
	}
	if err := os.MkdirAll(filepath.Join(*dir, "takes"), 0o700); err != nil {
		log.Fatal(err)
	}
	self, _ := os.Executable()
	m := filepath.Join(home, "models")
	l := &lab{dir: *dir, open: localvoice.Mic, engines: []engine{
		whisperEngine("small", "Whisper Small", "What Ask Shalom uses today. Runs on this Mac.", filepath.Join(real, "models"), ""),
		whisperEngine("turbo", "Whisper Turbo", "Whisper large-v3-turbo, three times the size. Runs on this Mac.", filepath.Join(real, "models"), filepath.Join(m, "turbo.bin")),
		parakeetEngine(filepath.Join(m, "parakeet")),
		appleEngine(filepath.Join(filepath.Dir(self), "apple-hear")),
	}}
	if *files != "" {
		l.open, l.player = player(strings.Split(*files, ",")), localvoice.FilePlayer{Dir: *dir}
	}
	l.load()
	if l.real = real; *owner != "" {
		l.real = *owner
	}
	_, err = cli.Find("codex")
	l.codex = err == nil
	l.brains.load(real)
	go func() { // so the first recording's times are fair too
		for _, e := range l.engines {
			e.warm()
		}
	}()
	if *serve != "" {
		log.Fatal(http.ListenAndServe(*serve, l))
	}
	app := application.New(application.Options{
		Name:   "Shalom Voice Lab",
		Assets: application.AssetOptions{Handler: l},
		Mac:    application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{Title: "Shalom Voice Lab", Width: 1080, Height: 860, MinWidth: 760, MinHeight: 600, URL: "/#" + *stt})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
