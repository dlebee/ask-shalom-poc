package localvoice

import (
	"context"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func bare(s string) []string {
	return strings.FieldsFunc(strings.ToLower(strings.ReplaceAll(s, "'", "")), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') })
}

// missing counts the words of said that are not in got, in order.
func missing(said, got string) (lost, all int) {
	return len(strings.Fields(leftOut(strings.Join(bare(said), " "), strings.Join(bare(got), " ")))), len(bare(said))
}

// TestLostWords counts the words of the owner, alone in the room, that the "only me" filter costs him.
func TestLostWords(t *testing.T) {
	dir, clip := os.Getenv("ASKSHALOM_VOICE_MODELS"), os.Getenv("ASKSHALOM_VOICE_CLIPS")
	if dir == "" || clip == "" {
		t.Skip("ASKSHALOM_VOICE_MODELS and ASKSHALOM_VOICE_CLIPS are not set")
	}
	// What he teaches is saved next to the models: never the real ones.
	home := filepath.Join(t.TempDir(), "models")
	if err := os.Symlink(dir, home); err != nil {
		t.Fatal(err)
	}
	dir = home
	v := New(dir, FileSource{}, nil)
	defer v.Close()
	for _, c := range []struct {
		name string
		snr  float64
		lift float64
	}{{"as taught", 0, 1}, {"room", 20, 1}, {"room, noisy", 10, 1}, {"room, livelier", 15, 1.1}} {
		if only := os.Getenv("ONLY"); only != "" && only != c.name {
			continue
		}
		raw, kept, gone, pulled, all, n := 0, 0, 0, 0, 0, 0
		for _, who := range owners {
			p := &person{dir: dir, match: v.me.match, sep: v.me.sep}
			lessonClip := clips(t, clip, who, []string{teachIt})[0]
			if err := p.learnFrom(lessonClip); err != nil {
				t.Fatal(err)
			}
			v.me.match, v.me.sep = p.match, p.sep
			print := p.learned()
			rng := rand.New(rand.NewSource(int64(who)))
			for i, x := range clips(t, clip, who, hisOwn) {
				if c.lift != 1 {
					x = stretch(x, c.lift)
				}
				if c.snr > 0 {
					x = room(x, rng, c.snr)
				}
				a, _ := v.w.transcribe(context.Background(), x)
				y, _ := p.his(print, x)
				b := ""
				if y != nil {
					b = a
					if &y[0] != &x[0] {
						pulled++
						b, _ = v.w.transcribe(context.Background(), y)
					}
				} else {
					gone++
				}
				l1, w := missing(hisOwn[i], a)
				l2, _ := missing(hisOwn[i], b)
				raw, kept, all, n = raw+l1, kept+l2, all+w, n+1
				if l2 > l1 {
					t.Logf("  %s %d: %q -> %q", c.name, who, a, b)
				}
			}
		}
		t.Logf("%-15s words lost of %d: %d unfiltered, %d filtered; %d of %d sentences dropped, %d reworked", c.name, all, raw, kept, gone, n, pulled)
	}
}
