// Package localvoice is a shalom.Voice that runs on this Mac alone: the microphone, a pause
// detector, whisper.cpp for speech to text and the system's voice for text to speech.
package localvoice

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

const needWhisper = "This copy of Ask Shalom is missing its speech program; install the app again."

type Voice struct {
	src  Source
	play Player
	w    *whisper

	mu      sync.Mutex
	percent int  // of a running download, else -1
	slow    bool // speech goes through the say command
}

// New keeps its models in dir. src and play default to this Mac's microphone and speakers.
func New(dir string, src Source, play Player) *Voice {
	if src == nil {
		src = mic{}
	}
	if play == nil {
		play = speakers{}
	}
	return &Voice{src: src, play: play, w: &whisper{dir: dir}, percent: -1}
}

// Warm wakes the synthesizer: its first words take most of a second, later ones a tenth of that.
func (v *Voice) Warm() { _ = v.toWAV(context.Background(), "Hi.", os.DevNull) }

func (v *Voice) Close() error { v.w.close(); return nil }

func (v *Voice) Hint(names []string) {
	v.w.mu.Lock()
	v.w.hints = names
	v.w.mu.Unlock()
}

func (v *Voice) Setup() shalom.VoiceSetup {
	s := shalom.VoiceSetup{Missing: []string{}}
	if findTool("whisper-server") == "" {
		s.Missing = append(s.Missing, needWhisper)
	}
	if _, ok := v.src.(mic); ok {
		if m := micProblem(); m != "" {
			s.Missing = append(s.Missing, m)
		}
	}
	var size int64
	for _, m := range models {
		if !m.present(v.w.dir) {
			size += m.size
		}
	}
	s.DownloadMB = int((size + 999_999) / 1_000_000)
	v.mu.Lock()
	s.Percent = v.percent
	v.mu.Unlock()
	s.Ready = len(s.Missing) == 0 && size == 0
	return s
}

func (v *Voice) setPercent(p int) {
	v.mu.Lock()
	v.percent = p
	v.mu.Unlock()
}

func (v *Voice) Install(ctx context.Context, progress func(int)) error {
	v.mu.Lock()
	if v.percent >= 0 {
		v.mu.Unlock()
		return errors.New("it is already downloading")
	}
	v.percent = 0
	v.mu.Unlock()
	defer v.setPercent(-1)
	var need []model
	var total, got int64
	for _, m := range models {
		if !m.present(v.w.dir) {
			need, total = append(need, m), total+m.size
		}
	}
	last := -1
	for _, m := range need {
		if err := m.fetch(ctx, v.w.dir, func(n int64) {
			got += n
			if p := int(got * 100 / total); p != last {
				last = p
				v.setPercent(p)
				progress(p)
			}
		}); err != nil {
			return err
		}
	}
	return nil
}

func (v *Voice) Listen(ctx context.Context) (<-chan shalom.Transcript, error) {
	if s := v.Setup(); !s.Ready {
		if len(s.Missing) > 0 {
			return nil, errors.New(strings.Join(s.Missing, " "))
		}
		return nil, errors.New("the speech model isn't downloaded yet")
	}
	frames, err := v.src.Open(ctx)
	if err != nil {
		return nil, err
	}
	go func() { _, _ = v.w.start(context.Background()) }() // load the model while the first words are said
	go v.Warm()
	out := make(chan shalom.Transcript, 16)
	go v.listen(frames, out)
	return out, nil
}

// partialEvery is how much new speech is worth another look at the sentence so far.
const partialEvery = Rate * 7 / 10

type heard struct {
	text string
	n    int // samples it covers
	err  error
}

// listen cuts frames into sentences. Each is transcribed while it is being said, so when the pause
// comes its words are usually there already.
func (v *Voice) listen(frames <-chan []float32, out chan<- shalom.Transcript) {
	defer close(out)
	var (
		det     = newVAD()
		audio   []float32 // preroll, then the sentence
		voiced  int       // where its last loud frame ends
		best    heard
		running chan heard
		asked   int
	)
	look := func() {
		snap := audio[:len(audio):len(audio)]
		asked, running = len(snap), make(chan heard, 1)
		go func(c chan heard) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			t, err := v.w.transcribe(ctx, snap)
			c <- heard{t, len(snap), err}
		}(running)
	}
	finish := func() {
		if running != nil {
			best, running = <-running, nil
		}
		if best.n < voiced || best.err != nil {
			look()
			best, running = <-running, nil
		}
		text := best.text
		if det.voiced < minVoiced {
			text = ""
		}
		out <- shalom.Transcript{Text: text, Final: true}
		audio, best, asked, voiced = nil, heard{}, 0, 0
	}
	for f := range frames {
		ev := det.push(f)
		audio = append(audio, f...)
		if !det.talking && ev == none {
			if extra := len(audio) - preroll*frameLen; extra > 0 {
				audio = append([]float32(nil), audio[extra:]...)
			}
			continue
		}
		if ev == begin {
			out <- shalom.Transcript{}
		}
		if det.quiet == 0 {
			voiced = len(audio)
		}
		if ev == end || len(audio) > 28*Rate { // whisper reads 30 s at a time
			finish()
			det.talking = false
			continue
		}
		select {
		case best = <-running:
			running = nil
			if best.err == nil && best.text != "" {
				out <- shalom.Transcript{Text: best.text}
			}
		default:
		}
		if running == nil && (len(audio)-asked >= partialEvery && det.quiet == 0 || det.quiet >= 10 && asked < voiced) {
			look()
		}
	}
	if det.talking {
		finish()
	}
}

var errNoSynth = errors.New("the system's speech synthesizer didn't answer")

// toWAV renders one sentence into path: in this process, or with the slower say command where the
// synthesizer has no run loop to work on.
func (v *Voice) toWAV(ctx context.Context, text, path string) error {
	v.mu.Lock()
	slow := v.slow
	v.mu.Unlock()
	if !slow {
		s, rate, err := render(ctx, text)
		if err == nil {
			return os.WriteFile(path, wavBytes(s, rate), 0o600)
		}
		if ctx.Err() != nil {
			return err
		}
		v.mu.Lock()
		v.slow = true
		v.mu.Unlock()
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/say", "-o", path, "--data-format=LEI16@22050", "-f", "-")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

// Speak renders and plays text sentence by sentence, each prepared while the one before is heard.
func (v *Voice) Speak(ctx context.Context, text string) error {
	dir, err := os.MkdirTemp("", "shalom-say")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type clip struct {
		path string
		err  error
	}
	clips := make(chan clip, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer close(clips)
		for i, s := range sentences(text) {
			p := filepath.Join(dir, string(rune('a'+i%26))+".wav")
			err := v.toWAV(ctx, s, p)
			select {
			case clips <- clip{p, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	defer func() { cancel(); <-done }()
	for c := range clips {
		if c.err != nil {
			return errors.Join(ctx.Err(), c.err)
		}
		if err := v.play.Play(ctx, c.path); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func sentences(text string) []string {
	var out []string
	start := 0
	rs := []rune(strings.TrimSpace(text))
	for i, r := range rs {
		last := i == len(rs)-1
		if last || strings.ContainsRune(".!?\n", r) && (r == '\n' || rs[i+1] == ' ' || rs[i+1] == '\n') {
			if s := strings.TrimSpace(string(rs[start : i+1])); s != "" {
				out = append(out, s)
			}
			start = i + 1
		}
	}
	return out
}
