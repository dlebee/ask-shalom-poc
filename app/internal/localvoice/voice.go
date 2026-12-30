// Package localvoice is a shalom.Voice that runs on this Mac alone: the microphone, a pause
// detector, whisper.cpp for speech to text, and the system's voice or Kokoro's for text to speech.
// Asked to, it hears one person only.
package localvoice

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

const needWhisper = "This copy of Ask Shalom is missing its speech program; install the app again."

type Voice struct {
	src  Source
	off  *atomic.Bool // muted
	play Player
	w    *whisper
	me   *person
	k    *kokoro
	text func(context.Context, []float32) (string, error) // another speech to text than w

	mu      sync.Mutex
	opt     shalom.VoiceOptions
	percent int       // of a running download, else -1
	slow    bool      // speech goes through the say command
	playing int       // clips being played now
	quiet   time.Time // when the last one ended
}

// New keeps its models in dir. src and play default to this Mac's microphone and speakers.
func New(dir string, src Source, play Player) *Voice {
	if src == nil {
		src = mic{}
	}
	if play == nil {
		play = speakers{}
	}
	off := &atomic.Bool{}
	return &Voice{src: muted{src, off}, off: off, play: play, w: &whisper{dir: dir}, me: &person{dir: dir}, k: &kokoro{dir: dir}, percent: -1}
}

// Warm wakes the synthesizer: its first words take most of a second, later ones a tenth of that.
func (v *Voice) Warm() { _ = v.toWAV(context.Background(), "Hi.", os.DevNull) }

func (v *Voice) Close() error { v.w.close(); v.k.close(); return nil }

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
	_, size := left(v.w.dir, models)
	s.DownloadMB = megabytes(size)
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
	need, _ := left(v.w.dir, models)
	return v.download(ctx, need, progress)
}

func (v *Voice) download(ctx context.Context, need []model, progress func(int)) error {
	v.mu.Lock()
	if v.percent >= 0 {
		v.mu.Unlock()
		return errors.New("something is already downloading")
	}
	v.percent = 0
	v.mu.Unlock()
	defer v.setPercent(-1)
	var total, got int64
	for _, m := range need {
		total += m.size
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
	if v.only() != nil {
		go v.me.warm()
	}
	if v.text == nil {
		go func() { _, _ = v.w.start(context.Background()) }() // load the model while the first words are said
	}
	go v.Warm()
	out := make(chan shalom.Transcript, 16)
	go v.listen(frames, out)
	return out, nil
}

// write also says whether the words are clear.
func (v *Voice) write(ctx context.Context, audio []float32) (string, bool, error) {
	if v.text != nil {
		t, err := v.text(ctx, audio)
		return t, true, err
	}
	return v.w.hear(ctx, audio)
}

// aloud says whether we are talking, or were a moment ago: what is heard then may be ourselves. The
// microphone's echo cancelling leaves a faint rest of it.
func (v *Voice) aloud() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.playing > 0 || time.Since(v.quiet) < 400*time.Millisecond
}

// echoBelow is how much quieter than the owner usually is a sound may be, in dB, before it is taken for
// what is left of our own voice. In a real call (2026-12-28) the owner stayed within 6, and the rest was 9 to 28 below.
const echoBelow = 10

// partialEvery is how much new speech is worth another look at the sentence so far.
const partialEvery = Rate * 7 / 10

type heard struct {
	text  string
	clear bool
	n     int // samples it covers
	err   error
}

// tellEvery is how often a sentence under way is checked for whose voice it is, until it is known.
const tellEvery = Rate * 3 / 10

// listen cuts frames into sentences, the owner's only when asked to. Each is transcribed while it is
// being said, so when the pause comes its words are usually there already.
func (v *Voice) listen(frames <-chan []float32, out chan<- shalom.Transcript) {
	defer close(out)
	var (
		det     = newVAD()
		audio   []float32 // preroll, then the sentence
		voiced  int       // where its last loud frame ends
		best    heard
		running chan heard
		asked   int
		me      = v.only()
		told    bool    // that somebody has started talking
		tried   int     // samples when last checked whose voice it is
		over    bool    // it began while we were talking ourselves
		usual   float64 // how loud the owner is, 0 until known
	)
	echo := func(x []float32) bool { return over && usual < 0 && loudness(x) < usual-echoBelow }
	tell := func() {
		if !told {
			told = true
			out <- shalom.Transcript{}
		}
	}
	look := func() {
		snap := audio[:len(audio):len(audio)]
		asked, running = len(snap), make(chan heard, 1)
		go func(c chan heard) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			t, clear, err := v.write(ctx, snap)
			c <- heard{t, clear, len(snap), err}
		}(running)
	}
	finish := func() {
		// The pause that told it was over counts too.
		paused, since := time.Duration(max(0, len(audio)-voiced))*time.Second/Rate, time.Now()
		if running != nil {
			best, running = <-running, nil
		}
		words := func() string { // of audio up to voiced
			if best.n < voiced || best.err != nil {
				look()
				best, running = <-running, nil
			}
			if det.voiced < minVoiced {
				return ""
			}
			return best.text
		}
		defer func() { audio, best, asked, voiced, told, tried = nil, heard{}, 0, 0, false, 0 }()
		from := min(max(0, len(audio)-1), preroll*frameLen/2)
		said := audio[from:max(from, voiced)]
		if echo(said) {
			if told {
				out <- shalom.Transcript{Final: true}
			}
			return
		}
		mine := func(text string) { // learn how loud the owner is
			if l := loudness(said); text != "" && !over {
				if usual == 0 {
					usual = l
				}
				usual += (l - usual) * 0.3
			}
		}
		if me == nil {
			if text := words(); text != "" || told {
				tell()
				mine(text)
				out <- shalom.Transcript{Text: text, Final: true, Unclear: text != "" && !best.clear, Took: paused + time.Since(since)}
			}
			return
		}
		sound, doubt := v.me.his(me, said)
		if m := v.me.learned(); m != nil { // it may know him better now
			me = m
		}
		text, clear := "", true
		if sound != nil && &sound[0] == &said[0] {
			text = words()
			clear = best.clear || text == ""
		} else if sound != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			text, clear, _ = v.write(ctx, sound)
			cancel()
		}
		if text != "" {
			tell()
		}
		mine(text)
		if told {
			out <- shalom.Transcript{Text: text, Final: true, Doubt: doubt, Unclear: text != "" && !clear, Took: paused + time.Since(since)}
		}
		if sound == nil || &sound[0] != &said[0] { // say what was left out
			if d := leftOut(words(), text); d != "" {
				out <- shalom.Transcript{Dropped: d}
			}
		}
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
			over = v.aloud()
		}
		if me == nil && !told && (!over || det.voiced >= minVoiced && !echo(audio[max(0, voiced-pieceLen):])) {
			tell()
		}
		if det.quiet == 0 {
			voiced = len(audio)
		}
		if ev == end || len(audio) > 28*Rate { // whisper reads 30 s at a time
			finish()
			det.talking = false
			continue
		}
		if me != nil && !told && voiced >= Rate && voiced-tried >= tellEvery {
			tried = voiced
			if !echo(audio[:voiced]) && v.me.like(me, audio[:voiced]) >= likeHim {
				tell()
			}
		}
		select {
		case best = <-running:
			running = nil
			// Not while somebody else is talking: those words would be theirs.
			if best.err == nil && best.text != "" && told && (me == nil || v.me.like(me, audio[max(0, voiced-pieceLen):voiced]) >= likePiece) {
				out <- shalom.Transcript{Text: best.text, Unclear: !best.clear}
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

// leftOut are the words of all that are not in kept, in order.
func leftOut(all, kept string) string {
	if kept == "" {
		return all
	}
	key := func(w string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, w)
	}
	a, b := strings.Fields(all), strings.Fields(kept)
	// the longest run of words they share, in order
	n := make([][]int, len(a)+1)
	for i := range n {
		n[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if key(a[i]) == key(b[j]) {
				n[i][j] = n[i+1][j+1] + 1
			} else {
				n[i][j] = max(n[i+1][j], n[i][j+1])
			}
		}
	}
	var out []string
	for i, j := 0, 0; i < len(a); {
		switch {
		case j < len(b) && key(a[i]) == key(b[j]):
			i, j = i+1, j+1
		case j < len(b) && n[i][j+1] > n[i+1][j]:
			j++
		default:
			out = append(out, a[i])
			i++
		}
	}
	return strings.Join(out, " ")
}

var errNoSynth = errors.New("the system's speech synthesizer didn't answer")

// toWAV renders one sentence into path: in this process, or with the slower say command where the
// synthesizer has no run loop to work on.
func (v *Voice) toWAV(ctx context.Context, text, path string) error {
	v.mu.Lock()
	slow, speaker, speed := v.slow, v.opt.Speaker, v.opt.Speed
	v.mu.Unlock()
	if speed <= 0 {
		speed = 1
	}
	if speaker != "" {
		if s, rate, err := v.k.say(text, speaker, speed); err == nil {
			return errors.Join(ctx.Err(), os.WriteFile(path, wavBytes(s, rate), 0o600))
		}
	}
	if !slow {
		s, rate, err := render(ctx, text, speed)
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
	cmd := exec.CommandContext(ctx, "/usr/bin/say", "-o", path, "--data-format=LEI16@22050", "-r", strconv.Itoa(int(175*speed)), "-f", "-")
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
		for i, s := range opening(sentences(text)) {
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
		v.mu.Lock()
		v.playing++
		v.mu.Unlock()
		err := v.play.Play(ctx, c.path)
		v.mu.Lock()
		v.playing--
		v.quiet = time.Now()
		v.mu.Unlock()
		if err != nil {
			return err
		}
	}
	return ctx.Err()
}

// opening cuts a long first sentence at a comma, so the first words come sooner.
func opening(s []string) []string {
	if len(s) == 0 || len(s[0]) < 70 {
		return s
	}
	if i := strings.Index(s[0][20:], ", "); i >= 0 {
		i += 20
		return append([]string{s[0][:i+1], s[0][i+2:]}, s[1:]...)
	}
	return s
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
