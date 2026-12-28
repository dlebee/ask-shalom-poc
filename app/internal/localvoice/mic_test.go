package localvoice

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestMicrophone opens this Mac's real microphone and speakers, twice, and plays silence. Nothing
// heard is kept. Only with ASKSHALOM_TEST_MIC=1, where the terminal may use the microphone.
func TestMicrophone(t *testing.T) {
	if os.Getenv("ASKSHALOM_TEST_MIC") == "" {
		t.Skip("ASKSHALOM_TEST_MIC is not set")
	}
	if m := micProblem(); m != "" {
		t.Fatal(m)
	}
	wav := filepath.Join(t.TempDir(), "silence.wav")
	if err := os.WriteFile(wav, wavBytes(make([]float32, 22050/2), 22050), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		ctx, cancel := context.WithCancel(context.Background())
		ch, err := mic{}.Open(ctx)
		if err != nil {
			t.Fatal(err)
		}
		played := make(chan error, 1)
		go func() { played <- speakers{}.Play(ctx, wav) }()
		n, sum := 0, 0.0
		for end := time.After(2 * time.Second); end != nil; {
			select {
			case f := <-ch:
				n += len(f)
				for _, x := range f {
					sum += float64(x * x)
				}
			case <-end:
				end = nil
			}
		}
		select {
		case err := <-played:
			if err != nil {
				t.Error("playing:", err)
			}
		default:
			t.Error("half a second of silence did not finish playing")
		}
		cancel()
		for range ch {
		}
		t.Logf("%.1f s heard, level %.5f", float64(n)/Rate, math.Sqrt(sum/float64(max(n, 1))))
		if n < Rate || sum == 0 {
			t.Error("the microphone gave no sound")
		}
	}
}
