//go:build darwin

package localvoice

import (
	"slices"
	"testing"
	"time"
)

// Loud noise stands in for the owner, fainter noise for somebody else.
func TestGate(t *testing.T) {
	const me, other = 0.3, 0.05
	g := newGate(func(x []float32) float64 {
		if loudness(x) > -20 {
			return 0.4
		}
		return 0.05
	})
	in := slices.Concat(noise(50, 0.0003), noise(100, me), noise(50, 0.0003), noise(100, other), noise(50, 0.0003), noise(20, me), noise(60, 0.0003))
	var out []float32
	late := 0
	for i := 0; i < len(in); i += frameLen {
		y := g.Push(in[i : i+frameLen])
		if out = append(out, y...); len(y) > 0 && loudness(y) > -30 {
			late = max(late, i+frameLen-(len(out)-len(y)))
		}
	}
	at := func(from, to int) float64 { return loudness(out[from*frameLen : to*frameLen]) }
	if len(out) < len(in)-Rate/2 {
		t.Fatalf("%d of %d samples came out", len(out), len(in))
	}
	if at(55, 145) < -18 || at(200, 300) > -80 || at(352, 368) < -18 {
		t.Fatalf("me %.0f, other %.0f, a short word of mine %.0f dB", at(55, 145), at(200, 300), at(352, 368))
	}
	if late > Rate*12/10 {
		t.Fatalf("%d ms late", late*1000/Rate)
	}
}

func TestSpot(t *testing.T) {
	hit, n := -1, 0
	s := NewSpot(func(x []float32) string {
		if loudness(x) > -20 {
			return "shalom"
		}
		return "hello"
	}, func(s string) bool { return s == "shalom" }, func(from int) { hit = from })
	in := slices.Concat(noise(50, 0.0003), noise(60, 0.05), noise(60, 0.0003), noise(60, 0.3), noise(60, 0.0003))
	for i := 0; i < len(in) && hit < 0; i += frameLen {
		s.Push(in[i : i+frameLen])
		n = i / frameLen
		time.Sleep(200 * time.Microsecond)
	}
	if from := hit / frameLen; from < 150 || from > 170 || n > 225 {
		t.Fatalf("began at frame %d, found at %d", from, n)
	}
}
