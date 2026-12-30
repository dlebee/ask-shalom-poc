package localvoice

import (
	"os"
	"testing"
)

// TestSpeed has each voice say the same at some speeds: LOCAL_SPEED is the folder of the voice models.
func TestSpeed(t *testing.T) {
	dir := os.Getenv("LOCAL_SPEED")
	if dir == "" {
		t.Skip("LOCAL_SPEED is not set")
	}
	const text = "Reviewer just finished the pipeline report. Want me to open it, or shall I read you the summary first?"
	for name, say := range map[string]func(speed float64) ([]float32, int, error){
		"fenrir": func(v float64) ([]float32, int, error) { return (&kokoro{dir: dir}).say(text, "fenrir", v) },
		"mac":    func(v float64) ([]float32, int, error) { return render(t.Context(), text, v) },
	} {
		long := map[float64]float64{}
		for _, v := range []float64{0.7, 1, 1.3, 1.6} {
			s, rate, err := say(v)
			if err != nil {
				t.Fatal(name, err)
			}
			long[v] = float64(len(s)) / float64(rate)
		}
		for v, l := range long {
			is := long[1] / l
			t.Logf("%s at %g: %.1f s, really %.2f", name, v, l, is)
			if is < v*0.85 || is > v*1.15 {
				t.Errorf("%s at %g is %.2f", name, v, is)
			}
		}
	}
}
