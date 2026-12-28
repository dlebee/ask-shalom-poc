package localvoice

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestWords counts how often the app's own words are heard as said. It needs ASKSHALOM_VOICE_MODELS.
func TestWords(t *testing.T) {
	dir := os.Getenv("ASKSHALOM_VOICE_MODELS")
	if dir == "" {
		t.Skip("ASKSHALOM_VOICE_MODELS is not set")
	}
	v := New(dir, FileSource{}, nil)
	defer v.Close()
	v.Hint([]string{"matias", "reviewer"})
	right, all := 0, 0
	for _, c := range [][2]string{ // what is said, and what must be in what is heard
		{"Show me the pane.", "pane"}, {"Open the pane for matias.", "pane"}, {"Close that pane.", "pane"}, {"What is in the other pane?", "pane"},
		{"Put both panes side by side.", "panes"}, {"Which session is this?", "session"}, {"Which silo is matias running in?", "silo"},
		{"Ask matias to open a pull request.", "matias"}, {"Is it running on Kevaso?", "kevaso"}, {"Ask Grok to look at it.", "grok"},
		// and words that must stay what they are
		{"My back is in pain today.", "pain"}, {"It plans the plane trip.", "plane"}, {"What a pain, the tests fail again.", "pain"},
	} {
		for _, voice := range []string{"Daniel", "Samantha", "Fred", "Moira"} {
			x, err := readWAV(say(t, "w", voice, c[0]))
			if err != nil {
				t.Fatal(err)
			}
			got, err := v.w.transcribe(context.Background(), x)
			if err != nil {
				t.Fatal(err)
			}
			all++
			ok := false
			for _, w := range strings.Fields(strings.ToLower(got)) {
				ok = ok || strings.Trim(w, ".,?!'\"") == c[1]
			}
			if ok {
				right++
			} else {
				t.Logf("%s: said %q, heard %q", voice, c[0], got)
			}
		}
	}
	t.Logf("%s: %d of %d right", filepath.Base(models[0].file), right, all)
	if right*100 < all*90 {
		t.Error("too many of the app's words are misheard")
	}
}
