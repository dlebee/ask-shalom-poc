package localvoice

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	sherpa "github.com/k2-fsa/sherpa-onnx-go-macos/v2"
)

// How the owner sounds later is not how he sounded when he taught it: further away, in a room, livelier.
// TestLaterVoice counts who is let through then. It needs ASKSHALOM_VOICE_MODELS, and a folder for its
// clips in ASKSHALOM_VOICE_CLIPS (made once, about three minutes).

var (
	owners  = []int{11, 12, 13, 15, 16, 26} // Kokoro's men
	family  = []int{2, 3, 9, 21}            // its women; at 1.28 times the pitch they stand in for children
	hisOwn  = []string{"Show me the pane for the reviewer.", "Yes, go ahead.", "What is the reviewer working on right now, and is it stuck?", "Ask matias to add a health check and open a pull request.", "No, the other session.", "Why did the pipeline fail this morning? Tell me the short version."}
	theirs  = []string{"Daddy, can you come and look at my drawing?", "Is dinner ready yet?", "I don't want to go to bed now, it is still early.", "Where is my other shoe?"}
	teachIt = lesson[:420]
)

func clips(t *testing.T, dir string, who int, texts []string) (out [][]float32) {
	k := &kokoro{dir: os.Getenv("ASKSHALOM_VOICE_MODELS")}
	defer k.close()
	for i, s := range texts {
		p := filepath.Join(dir, fmt.Sprintf("%d-%d-%d.wav", who, len(texts), i))
		if x, err := readWAV(p); err == nil {
			out = append(out, x)
			continue
		}
		if _, _, err := k.say("Hi.", "heart"); err != nil {
			t.Fatal(err)
		}
		var a *sherpa.GeneratedAudio = k.tts.Generate(s, who, 1)
		x := stretch(a.Samples, float64(a.SampleRate)/Rate)
		if err := os.WriteFile(p, wavBytes(x, Rate), 0o600); err != nil {
			t.Fatal(err)
		}
		out = append(out, x)
	}
	return out
}

// stretch reads x at step times the speed: its pitch and pace go up with it.
func stretch(x []float32, step float64) []float32 {
	out := make([]float32, int(float64(len(x)-1)/step))
	for i := range out {
		at := float64(i) * step
		j := int(at)
		w := float32(at - float64(j))
		out[i] = x[j]*(1-w) + x[j+1]*w
	}
	return out
}

// room is x heard from across a room: echo, dull highs, some noise.
func room(x []float32, rng *rand.Rand, snr float64) []float32 {
	h := make([]float32, Rate*45/100)
	for i := rng.Intn(24); i < len(h); i += 1 + rng.Intn(23) { // one echo in twelve, to be quick
		h[i] = float32(rng.NormFloat64() * math.Exp(-6.9*float64(i)/float64(len(h))) * 0.035 * math.Sqrt(12))
	}
	h[0] = 1
	var at []int
	for i, a := range h {
		if a != 0 {
			at = append(at, i)
		}
	}
	out := make([]float32, len(x))
	for i, a := range x {
		if a == 0 {
			continue
		}
		for _, j := range at {
			if i+j < len(out) {
				out[i+j] += a * h[j]
			}
		}
	}
	low := float32(0)
	for i := range out {
		low += 0.62 * (out[i] - low)
		out[i] = low
	}
	n := make([]float32, len(out))
	for i := range n {
		n[i] = float32(rng.NormFloat64())
	}
	n = level(n, out, -snr)
	for i := range out {
		out[i] += n[i]
	}
	return out
}

func TestLaterVoice(t *testing.T) {
	models, dir := os.Getenv("ASKSHALOM_VOICE_MODELS"), os.Getenv("ASKSHALOM_VOICE_CLIPS")
	if models == "" || dir == "" {
		t.Skip("ASKSHALOM_VOICE_MODELS and ASKSHALOM_VOICE_CLIPS are not set")
	}
	var others [][]float32
	for _, w := range family {
		for i, x := range clips(t, dir, w, theirs) {
			if i%2 == 0 {
				x = stretch(x, 1.28)
			}
			others = append(others, x)
		}
	}
	ways := []struct {
		name string
		do   func([]float32, *rand.Rand) []float32
	}{
		{"as taught", func(x []float32, _ *rand.Rand) []float32 { return x }},
		{"in a room", func(x []float32, r *rand.Rand) []float32 { return room(x, r, 18) }},
		{"livelier, in a room", func(x []float32, r *rand.Rand) []float32 { return room(stretch(x, 1.07), r, 14) }},
	}
	home := filepath.Join(t.TempDir(), "models")
	if err := os.Symlink(models, home); err != nil {
		t.Fatal(err)
	}
	p := &person{dir: home}
	for _, w := range ways {
		rng := rand.New(rand.NewSource(1))
		var him, cut, wrong, mixed, mixes int
		var likes []float64
		for k, o := range owners {
			if err := p.learnFrom(clips(t, dir, o, []string{teachIt})[0]); err != nil {
				t.Fatal(err)
			}
			for i, x := range clips(t, dir, o, hisOwn) {
				x = w.do(x, rng)
				likes = append(likes, p.like(p.learned(), x))
				s, _ := p.his(p.learned(), x)
				switch {
				case s == nil:
					him++
				case &s[0] != &x[0]:
					cut++
				}
				if i == 0 || i == 3 { // somebody else goes on right after him
					y := w.do(others[(k*3+i)%len(others)], rng)
					y = level(y, x, 0)
					both := append(append([]float32(nil), x...), y...)
					s, _ := p.his(p.learned(), both)
					mixes++
					if s != nil && loudness(s[len(x)+Rate/2:]) > loudness(both)-20 {
						mixed++
					}
				}
			}
			for i, y := range others {
				if i%4 == k%4 {
					if s, _ := p.his(p.learned(), w.do(y, rng)); s != nil {
						wrong++
					}
				}
			}
		}
		n := len(owners) * len(hisOwn)
		mean := 0.0
		for _, l := range likes {
			mean += l / float64(len(likes))
		}
		if him > n/4 || wrong > 0 || mixed > 0 {
			t.Errorf("%s: he is dropped too often, or others get in", w.name)
		}
		t.Logf("%-20s him: %2d/%d dropped, %2d cut (mean likeness %.2f); others alone let in %d/%d; others after him let in %d/%d", w.name, him, n, cut, mean, wrong, len(owners)*len(others)/4, mixed, mixes)
	}
}
