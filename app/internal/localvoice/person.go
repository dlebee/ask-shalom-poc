package localvoice

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	sherpa "github.com/k2-fsa/sherpa-onnx-go-macos/v2"
)

// Listening to one person (experiment E025). A small model turns speech into 192 numbers that say
// whose voice it is; a second one pulls that voice out of a mix. Both run on this Mac.

// A sentence is likeSure his without more ado, and his at likeHim, also after pulling his voice out.
// A short one says less about who it is: from likeShort on it passes, but in doubt.
const (
	likeSure  = 0.60
	likeHim   = 0.50
	likeShort = 0.40
	shortLen  = Rate * 12 / 10
	// While he is still talking: enough to show his words and stop an answer.
	likeSoFar = 0.45

	learnLen = 20 * Rate
	pullLen  = 8 * Rate // what the second model takes at a time
)

// voicePrint is all that is kept of the owner's voice.
type voicePrint struct {
	Match []float32 `json:"match"`
	Pull  []float32 `json:"pull"`
	Made  time.Time `json:"made"`
}

// person knows the owner's voice.
type person struct {
	dir string // models

	mu    sync.Mutex
	match *sherpa.SpeakerEmbeddingExtractor
	sep   *coreML
	print *voicePrint
	read  bool
}

func (p *person) file() string { return filepath.Join(filepath.Dir(p.dir), "my-voice.json") }

func (p *person) learned() *voicePrint {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.read {
		p.read = true
		var v voicePrint
		if b, err := os.ReadFile(p.file()); err == nil && json.Unmarshal(b, &v) == nil && len(v.Match) > 0 && len(v.Pull) > 0 {
			p.print = &v
		}
	}
	return p.print
}

func (p *person) save(v *voicePrint) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.WriteFile(p.file(), b, 0o600); err != nil {
		return err
	}
	p.mu.Lock()
	p.print, p.read = v, true
	p.mu.Unlock()
	return nil
}

func (p *person) forget() error {
	p.mu.Lock()
	p.print, p.read = nil, true
	p.mu.Unlock()
	if err := os.Remove(p.file()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (p *person) matcher() (*sherpa.SpeakerEmbeddingExtractor, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.match != nil {
		return p.match, nil
	}
	if !matchModel.present(p.dir) {
		return nil, errors.New("the voice model isn't installed")
	}
	p.match = sherpa.NewSpeakerEmbeddingExtractor(&sherpa.SpeakerEmbeddingExtractorConfig{Model: filepath.Join(p.dir, matchModel.file), NumThreads: 2, Provider: "cpu"})
	if p.match == nil {
		return nil, errors.New("the voice model would not load")
	}
	return p.match, nil
}

// embed describes whose voice x is, at length 1.
func (p *person) embed(x []float32) ([]float32, error) {
	m, err := p.matcher()
	if err != nil {
		return nil, err
	}
	if len(x) < Rate/4 {
		return nil, errors.New("too short to tell whose voice it is")
	}
	s := m.CreateStream()
	defer sherpa.DeleteOnlineStream(s)
	s.AcceptWaveform(Rate, x)
	s.InputFinished()
	return unit(m.Compute(s)), nil
}

func unit(v []float32) []float32 {
	n := 0.0
	for _, x := range v {
		n += float64(x) * float64(x)
	}
	if n = math.Sqrt(n); n == 0 {
		return v
	}
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = float32(float64(x) / n)
	}
	return out
}

func dot(a, b []float32) float64 {
	if len(a) != len(b) {
		return -1
	}
	s := 0.0
	for i := range a {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

// like is how much x sounds like the owner: about 0.8 for him, 0.1 for others, -1 for nothing.
func (p *person) like(v *voicePrint, x []float32) float64 {
	if loudness(x) < -60 {
		return -1
	}
	e, err := p.embed(x)
	if err != nil {
		return -1
	}
	return dot(v.Match, e)
}

// describe is the second model's own way to know a voice.
func (p *person) describe(x []float32) ([]float32, error) {
	m, err := loadCoreML(filepath.Join(p.dir, tseDir, "BSRNNSpeakerEmbedding.mlmodelc"))
	if err != nil {
		return nil, err
	}
	defer m.close()
	rows, n := fbank(x)
	n = min(n, 1600)
	if n < 50 {
		return nil, errors.New("too short to learn a voice")
	}
	return m.run(rows[:n*mels], []int32{1, int32(n), mels}, nil, nil, 192)
}

// separator loads the second model. Call with p.mu held.
func (p *person) separator() error {
	if p.sep != nil {
		return nil
	}
	m, err := loadCoreML(filepath.Join(p.dir, tseDir, "BSRNNSeparator8s.mlmodelc"))
	if err == nil {
		p.sep = m
	}
	return err
}

// warm loads both models while the first words are said.
func (p *person) warm() {
	_, _ = p.matcher()
	p.mu.Lock()
	_ = p.separator()
	p.mu.Unlock()
}

// pull is the owner's voice out of x.
func (p *person) pull(v *voicePrint, x []float32) ([]float32, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.separator(); err != nil {
		return nil, err
	}
	const fade = Rate // longer sentences go in pieces that overlap by a second
	out := make([]float32, len(x))
	for from := 0; ; from += pullLen - fade {
		piece := make([]float32, pullLen)
		n := copy(piece, x[from:])
		s, frames := stft(piece)
		y, err := p.sep.run(s, []int32{1, 2, stBins, int32(frames)}, v.Pull, []int32{1, 192}, len(s))
		if err != nil {
			return nil, err
		}
		for i, a := range istft(y, frames, pullLen)[:n] {
			if w := float32(i) / fade; from > 0 && w < 1 {
				a = out[from+i]*(1-w) + a*w
			}
			out[from+i] = a
		}
		if from+n >= len(x) {
			return out, nil
		}
	}
}

// A sentence is also judged piece by piece: someone who talks right after him, without a pause, is in
// the same sentence.
const (
	pieceLen  = Rate * 12 / 10
	pieceStep = Rate * 4 / 10
	likePiece = 0.30 // a piece below this has somebody else in it
	likeKeep  = 0.35 // and once his voice is pulled out, what is below this is not him
)

// pieces is how much each pieceStep of x sounds like the owner: the mean of the pieces that cover it.
// Quiet steps count as his.
func (p *person) pieces(v *voicePrint, x []float32) []float64 {
	n := (len(x) + pieceStep - 1) / pieceStep
	sum, by := make([]float64, n), make([]float64, n)
	var starts []int
	for from := 0; ; from += pieceStep {
		if from+pieceLen >= len(x) {
			starts = append(starts, max(0, len(x)-pieceLen))
			break
		}
		starts = append(starts, from)
	}
	likes := make([]float64, len(starts))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for k, from := range starts {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			likes[k] = p.like(v, x[from:min(len(x), from+pieceLen)])
		})
	}
	wg.Wait()
	for k, from := range starts {
		for c := from / pieceStep; c < n && c*pieceStep < from+pieceLen; c++ {
			sum[c] += likes[k]
			by[c]++
		}
	}
	loud := loudness(x)
	for c := range sum {
		sum[c] /= max(1, by[c])
		if loudness(x[c*pieceStep:min(len(x), (c+1)*pieceStep)]) < loud-25 {
			sum[c] = 1
		}
	}
	return sum
}

// his decides about one finished sentence: the sound to transcribe (x itself, only the owner's part of
// it, or nil when it isn't him), and whether that is in doubt.
func (p *person) his(v *voicePrint, x []float32) (sound []float32, doubt bool) {
	l := p.like(v, x)
	if len(x) < shortLen {
		if l >= likeShort {
			return x, l < likeHim
		}
		return nil, false
	}
	if l >= likeSure && slices.Min(p.pieces(v, x)) >= likePiece {
		return x, false
	}
	// Somebody else is in there: pull his voice out, and silence what still isn't him.
	y, err := p.pull(v, x)
	if err != nil {
		return nil, false
	}
	var kept []float32
	for c, l := range p.pieces(v, y) {
		piece := y[c*pieceStep : min(len(y), (c+1)*pieceStep)]
		if l < likeKeep {
			clear(piece)
		} else {
			kept = append(kept, piece...)
		}
	}
	if len(kept) < Rate/2 || p.like(v, kept) < likeHim {
		return nil, false
	}
	return y, false
}

// learn listens until it has learnLen of speech.
func (p *person) learn(ctx context.Context, src Source, progress func(float64)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	frames, err := src.Open(ctx)
	if err != nil {
		return err
	}
	det := newVAD()
	var heard []float32
	quiet := 0
	for f := range frames {
		det.push(f)
		if det.talking && det.quiet < 10 {
			heard = append(heard, f...)
			quiet = 0
			if len(heard)%(Rate/5) < frameLen {
				progress(min(1, float64(len(heard))/learnLen))
			}
		} else if quiet++; quiet > 30*50 {
			return errors.New("I can't hear you. Check the microphone and read the text aloud")
		}
		if len(heard) >= learnLen {
			break
		}
	}
	cancel()
	go func() { // let the microphone close
		for range frames {
		}
	}()
	if len(heard) < learnLen {
		return context.Cause(ctx)
	}
	return p.learnFrom(heard)
}

func (p *person) learnFrom(heard []float32) error {
	all, err := p.embed(heard)
	if err != nil {
		return err
	}
	// One person throughout sounds like one person: every part like every other.
	var parts [][]float32
	for i := 0; i+5*Rate <= len(heard); i += 5 * Rate {
		e, err := p.embed(heard[i : i+5*Rate])
		if err != nil {
			return err
		}
		for _, o := range parts {
			if dot(o, e) < likeHim {
				return errors.New("I heard more than one voice, or too much noise. Try again when it's quiet")
			}
		}
		parts = append(parts, e)
	}
	pull, err := p.describe(heard)
	if err != nil {
		return err
	}
	return p.save(&voicePrint{Match: all, Pull: pull, Made: time.Now().UTC()})
}
