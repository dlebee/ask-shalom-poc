package localvoice

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// While muted not one sample of the microphone gets further, and after it all does.
func TestMute(t *testing.T) {
	loud := make([]float32, Rate) // a second
	for i := range loud {
		loud[i] = 0.5
	}
	f := filepath.Join(t.TempDir(), "a.wav")
	if err := os.WriteFile(f, wavBytes(loud, Rate), 0o600); err != nil {
		t.Fatal(err)
	}
	v := New(t.TempDir(), FileSource{Paths: []string{f}}, FilePlayer{})
	v.Mute(true)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	in, err := v.src.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for range 10 {
		for _, s := range <-in {
			if s != 0 {
				t.Fatal("heard while muted")
			}
		}
	}
	v.Mute(false)
	for n := 0; ; n++ {
		if (<-in)[0] != 0 {
			break
		}
		if n > 100 {
			t.Fatal("still silent")
		}
	}
}
