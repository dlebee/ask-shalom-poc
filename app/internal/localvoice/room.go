package localvoice

import (
	"math"
	"math/rand"
)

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

// elsewhere is how the owner may sound another time, made from the lesson: across a room, in a noisy
// one, livelier. His voice print has these too, so he need not sit as he did when he taught it.
func elsewhere(x []float32) [][]float32 {
	x = x[:min(len(x), 12*Rate)]
	rng := rand.New(rand.NewSource(7))
	// No livelier than this: at 1.14 women and children start to sound like him.
	return [][]float32{room(x, rng, 20), room(x, rng, 10), room(stretch(x, 1.08), rng, 15)}
}

// level brings x to the loudness of ref, db above it.
func level(x, ref []float32, db float64) []float32 {
	g := float32(math.Pow(10, (loudness(ref)-loudness(x)+db)/20))
	out := make([]float32, len(x))
	for i := range x {
		out[i] = x[i] * g
	}
	return out
}
