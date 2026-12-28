package localvoice

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"testing"
)

// The transform has to give back what went in.
func TestSTFT(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	x := make([]float32, 128000)
	for i := range x {
		x[i] = float32(r.NormFloat64()) * 0.1
	}
	s, frames := stft(x)
	if frames != 1001 {
		t.Fatal(frames)
	}
	for i, y := range istft(s, frames, len(x)) {
		if math.Abs(float64(y-x[i])) > 1e-4 {
			t.Fatalf("sample %d: %v, was %v", i, y, x[i])
		}
	}
}

// testdata/fbank.json is kaldi-native-fbank 1.x on the same sound (testdata/fbank.py).
func TestFbank(t *testing.T) {
	b, err := os.ReadFile("testdata/fbank.json")
	if err != nil {
		t.Fatal(err)
	}
	var want [][]float64
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	x := make([]float32, 8000)
	for i := range x {
		s := float64(i) / Rate
		x[i] = float32(0.3*math.Sin(2*math.Pi*(200+900*s)*s) + 0.1*math.Sin(2*math.Pi*3100*s))
	}
	got, frames := fbank(x)
	if frames != len(want) {
		t.Fatalf("%d frames, want %d", frames, len(want))
	}
	for f := range want {
		for m := range want[f] {
			if d := math.Abs(float64(got[f*mels+m]) - want[f][m]); d > 0.02 {
				t.Fatalf("frame %d bin %d: %v, want %v", f, m, got[f*mels+m], want[f][m])
			}
		}
	}
}
