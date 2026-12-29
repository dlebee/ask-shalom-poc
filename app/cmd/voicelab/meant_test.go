package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom/models"
)

// TestMeant has AIs work out what was said in the lab's own recordings (VOICELAB_TAKES, their folder),
// from what each speech model heard, and counts the words wrong before and after. VOICELAB_AI lists the AIs.
func TestMeant(t *testing.T) {
	dir := os.Getenv("VOICELAB_TAKES")
	if dir == "" {
		t.Skip("VOICELAB_TAKES is not set")
	}
	fs, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	slices.Sort(fs)
	var takes []take
	for _, f := range fs {
		var x take
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &x) == nil && x.Truth != "" {
			takes = append(takes, x)
		}
	}
	for _, ai := range strings.Split(os.Getenv("VOICELAB_AI"), ",") {
		for _, stt := range []string{"small", "turbo", "parakeet", "apple"} {
			t.Run(ai+"/"+stt, func(t *testing.T) {
				t.Parallel()
				m, stop, err := models.Pick(session.ModelPick{Model: ai})
				if err != nil {
					t.Fatal(err)
				}
				defer stop()
				b := newBrain(m)
				var before, after, broke, all int
				var took []time.Duration
				for _, x := range takes {
					i := slices.IndexFunc(x.Results, func(r *result) bool { return r.ID == stt && r.Text != "" })
					if i < 0 {
						continue
					}
					heard := x.Results[i].Text
					at := time.Now()
					r, err := b.understand(context.Background(), heard)
					if err != nil {
						t.Error(err)
						continue
					}
					took = append(took, time.Since(at))
					_, w0, n := compare(x.Truth, heard)
					_, w1, _ := compare(x.Truth, r.Meant)
					before, after, all = before+w0, after+w1, all+n
					if w1 > w0 {
						broke++
					}
					if _, d, _ := compare(heard, r.Meant); d > 0 || !r.Sure {
						t.Logf("%d>%d sure=%v\n   said  %s\n   heard %s\n   meant %s\n   reply %s", w0, w1, r.Sure, x.Truth, heard, r.Meant, r.Answer)
					}
				}
				slices.Sort(took)
				t.Logf("TOTAL %s %s: words wrong of %d: %d heard, %d after the AI; made worse %d times; median %v, slowest %v", ai, stt, all, before, after, broke, took[len(took)/2].Round(10*time.Millisecond), took[len(took)-1].Round(10*time.Millisecond))
			})
		}
	}
}
