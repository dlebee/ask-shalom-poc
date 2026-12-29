//go:build darwin

package localvoice

import (
	"context"
	"slices"
	"testing"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

// While we talk, the faint rest of our own voice is left out; the owner's usual loudness still gets through,
// and so do quiet words when we are silent.
func TestOwnVoiceLeftOut(t *testing.T) {
	const loud, faint = 0.3, 0.03 // 20 dB apart
	for _, c := range []struct {
		name  string
		level float32
		aloud int
		want  int
	}{
		{"our own rest", faint, 1, 1},
		{"the owner breaks in", loud, 1, 2},
		{"quiet words, nobody else talking", faint, 0, 2},
	} {
		v := New(t.TempDir(), nil, FilePlayer{})
		v.HearWith(func(context.Context, []float32) (string, error) { return "words", nil })
		in, out := make(chan []float32), make(chan shalom.Transcript, 64)
		go v.listen(in, out)
		feed := func(x []float32) {
			for f := range slices.Chunk(x, frameLen) {
				in <- f
			}
		}
		go func() {
			feed(slices.Concat(noise(50, 0.0005), noise(80, loud), noise(50, 0.0005)))
			v.mu.Lock()
			v.playing = c.aloud
			v.mu.Unlock()
			feed(slices.Concat(noise(80, c.level), noise(60, 0.0005)))
			close(in)
		}()
		got := 0
		for tr := range out {
			if tr.Final && tr.Text != "" {
				got++
			}
		}
		if got != c.want {
			t.Errorf("%s: %d sentences, want %d", c.name, got, c.want)
		}
	}
}
