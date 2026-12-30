package localvoice

import (
	"os"
	"slices"
	"testing"
)

// TestClear: phrases are clear, and the same ones played backwards mostly aren't. It needs ASKSHALOM_VOICE_MODELS.
func TestClear(t *testing.T) {
	dir := os.Getenv("ASKSHALOM_VOICE_MODELS")
	if dir == "" {
		t.Skip("ASKSHALOM_VOICE_MODELS is not set")
	}
	v := New(dir, FileSource{}, nil)
	defer v.Close()
	said, garbled, n := 0, 0, 0
	for _, text := range []string{"What is the status of the login session?", "Hold on a second.", "Show me the other pane.", "Ask the reviewer what is left to do.", "No, use the second one.", "What about the Windows one?", "Push it and restart."} {
		for _, voice := range []string{"Daniel", "Samantha", "Moira", "Karen", "Rishi"} {
			x, err := readWAV(say(t, "w", voice, text))
			if err != nil {
				t.Fatal(err)
			}
			n++
			if got, clear, err := v.w.hear(t.Context(), x); err != nil {
				t.Fatal(err)
			} else if clear && got != "" {
				said++
			} else {
				t.Logf("%s: %q heard as %q, unclear", voice, text, got)
			}
			slices.Reverse(x)
			if got, clear, _ := v.w.hear(t.Context(), x); clear && got != "" {
				garbled++
				t.Logf("%s: backwards passes as %q", voice, got)
			}
		}
	}
	t.Logf("clear: %d of %d said, %d of %d backwards", said, n, garbled, n)
	if said < n || garbled*5 > n*2 {
		t.Fail()
	}
}
