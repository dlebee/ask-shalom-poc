// Voice Lab: speak once, and see side by side what the app hears today and what other speech engines hear.
// A throwaway for choosing one; build it with cmd/voicelab/build.sh. Recordings stay on this Mac.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/dlebee/ask-shalom-poc/app/internal/localvoice"
)

//go:embed lab.html
var page []byte

// A result is what one engine made of one recording.
type result struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Dropped string `json:"dropped,omitempty"` // left out as somebody else's
	Error   string `json:"error,omitempty"`
	Ms      int64  `json:"ms"`
	Steps   []word `json:"steps"`
	Wrong   int    `json:"wrong"`
	Done    bool   `json:"done"`
}

type take struct {
	ID      string    `json:"id"`
	Card    string    `json:"card"` // "" is free talk
	Raw     bool      `json:"raw"`
	Filter  bool      `json:"filter"`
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
	dir     string
	engines []engine
	today   *today
	open    func(raw bool) localvoice.Source

	mu      sync.Mutex
	takes   []*take // oldest first
	now     *take
	stop    context.CancelFunc
	level   float64
	since   time.Time
	busy    bool
	problem string
	once    sync.Once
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

func (l *lab) start(card, truth string, raw bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.now != nil || l.busy {
		return errors.New("still busy with the last one")
	}
	ctx, cancel := context.WithCancel(context.Background())
	l.now = &take{ID: time.Now().Format("20060102-150405"), Card: card, Truth: truth, Raw: raw}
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
	live := make(feed, 6000)
	said, err := l.today.listen(live)
	if err != nil {
		fail(err)
		return
	}
	l.mu.Lock()
	l.since = time.Now()
	l.mu.Unlock()
	var audio []float32
	for f := range in {
		audio = append(audio, f...)
		select {
		case live <- f:
		default:
		}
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
	stopped := time.Now()
	close(live)
	t.Secs, t.Filter = float64(len(audio))/localvoice.Rate, l.today.filter
	path := filepath.Join(l.dir, "takes", t.ID+".wav")
	if err := os.WriteFile(path, localvoice.WAV(audio), 0o600); err != nil {
		fail(err)
		return
	}
	l.mu.Lock()
	t.Results = append(t.Results, &result{ID: "today"})
	for _, e := range l.engines {
		t.Results = append(t.Results, &result{ID: e.ID})
	}
	l.takes, l.now, l.busy = append(l.takes, t), nil, true
	l.mu.Unlock()
	done := func(r *result, text, dropped string, err error, took time.Duration) {
		l.mu.Lock()
		defer l.mu.Unlock()
		r.Text, r.Dropped, r.Ms, r.Done = text, dropped, took.Milliseconds(), true
		if err != nil {
			r.Error = err.Error()
		}
		t.score()
	}
	h := <-said
	done(t.Results[0], h.text, h.dropped, nil, time.Since(stopped))
	for i, e := range l.engines { // one at a time, so the times are fair
		at := time.Now()
		text, err := e.text(path, audio)
		done(t.Results[i+1], text, "", err, time.Since(at))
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
		es := []info{{"today", "The app today", "Small Whisper. Cuts at your pauses, and drops what it thinks is somebody else."}}
		for _, e := range l.engines {
			es = append(es, info{e.ID, e.Name, e.Note})
		}
		secs := 0.0
		if l.now != nil && !l.since.IsZero() {
			secs = time.Since(l.since).Seconds()
		}
		answer(map[string]any{"engines": es, "takes": l.takes, "recording": l.now != nil, "ready": secs > 0, "secs": secs, "level": l.level, "busy": l.busy, "problem": l.problem}, nil)
	case "/start":
		answer("ok", l.start(q.Get("card"), q.Get("truth"), q.Get("raw") == "1"))
	case "/stop":
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.now != nil {
			l.stop()
		}
		answer("ok", nil)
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
	dir := flag.String("dir", "", "where recordings go")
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
	l := &lab{dir: *dir, open: localvoice.Mic, today: &today{real: real, dir: *dir}, engines: []engine{
		whisperEngine("small", "Today's model, nothing dropped", "The same small Whisper on the whole recording.", filepath.Join(real, "models"), ""),
		whisperEngine("turbo", "Whisper Turbo", "Whisper large-v3-turbo, three times the size. Runs on this Mac.", filepath.Join(real, "models"), filepath.Join(m, "turbo.bin")),
		parakeetEngine(filepath.Join(m, "parakeet")),
		appleEngine(filepath.Join(filepath.Dir(self), "apple-hear")),
	}}
	if *files != "" {
		l.open = player(strings.Split(*files, ","))
	}
	l.load()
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
	app.Window.NewWithOptions(application.WebviewWindowOptions{Title: "Shalom Voice Lab", Width: 1080, Height: 860, MinWidth: 760, MinHeight: 600, URL: "/"})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
