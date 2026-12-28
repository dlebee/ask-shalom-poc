package localvoice

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

// saidBy is text in one of the Mac's voices.
func saidBy(t *testing.T, voice, text string) []float32 {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a.wav")
	if out, err := exec.Command("say", "-v", voice, "-o", p, "--data-format=LEI16@16000", text).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	x, err := readWAV(p)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func quietFor(seconds float64) []float32 { return noise(int(seconds*50), 0.0005) }

// level brings x to the loudness of ref, db above it.
func level(x, ref []float32, db float64) []float32 {
	g := float32(math.Pow(10, (loudness(ref)-loudness(x)+db)/20))
	out := make([]float32, len(x))
	for i := range x {
		out[i] = x[i] * g
	}
	return out
}

type soundSource struct{ x []float32 }

func (s soundSource) Open(context.Context) (<-chan []float32, error) {
	ch := make(chan []float32, len(s.x)/frameLen+1)
	for i := 0; i+frameLen <= len(s.x); i += frameLen {
		ch <- s.x[i : i+frameLen]
	}
	close(ch)
	return ch, nil
}

const lesson = "The quick morning train left the station a little late, but nobody seemed to mind. Outside, the hills were green and the river ran high after a week of rain. " +
	"I like to plan my day before breakfast, with a cup of coffee and a short list of things that matter. Then I look at what broke overnight, fix the small things first, and leave the hard ones for later. " +
	"My children wake up around seven, and after that the house is never quiet again. We talk about school, about football, and about what to cook for dinner."

// TestOneVoice needs the models: ASKSHALOM_VOICE_MODELS, with everything installed.
func TestOneVoice(t *testing.T) {
	have := os.Getenv("ASKSHALOM_VOICE_MODELS")
	if have == "" {
		t.Skip("ASKSHALOM_VOICE_MODELS is not set")
	}
	dir := filepath.Join(t.TempDir(), "models") // so that the voice learned here goes elsewhere
	if err := os.Symlink(have, dir); err != nil {
		t.Fatal(err)
	}
	teach := New(dir, soundSource{append(quietFor(1), saidBy(t, "Daniel", lesson)...)}, nil)
	part := 0.0
	if err := teach.Learn(context.Background(), func(p float64) { part = p }); err != nil || part < 0.95 {
		t.Fatal(err, part)
	}
	if st, err := os.Stat(filepath.Join(filepath.Dir(dir), "my-voice.json")); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatal(err)
	}
	both := New(dir, soundSource{append(append(quietFor(1), saidBy(t, "Daniel", lesson[:200])...), saidBy(t, "Samantha", lesson[200:])...)}, nil)
	if err := both.Learn(context.Background(), func(float64) {}); err == nil || !strings.Contains(err.Error(), "more than one voice") {
		t.Fatalf("two people taught it: %v", err)
	}

	him := saidBy(t, "Daniel", "Ask reviewer to run the tests again and tell me the result.")
	kid := saidBy(t, "Junior", "Daddy, can I have some ice cream? You said I could have it after dinner today.")
	her := saidBy(t, "Samantha", "Dinner is almost ready, can you please come and set the table?")
	over := func(a, b []float32) []float32 {
		out := append([]float32(nil), a...)
		for i := range min(len(a), len(b)) {
			out[i] += b[i]
		}
		return out
	}
	var all []float32
	for _, x := range [][]float32{kid, him, her, over(him, level(kid, him, 0)), over(him, level(her, him, 3)), append(append([]float32(nil), him...), level(kid, him, 0)...), saidBy(t, "Daniel", "Yes, go ahead.")} {
		all = append(append(all, quietFor(1.2)...), x...)
	}
	all = append(all, quietFor(1.5)...)
	hear := func(only bool) (out []string) {
		v := New(dir, soundSource{all}, nil)
		defer v.Close()
		v.Tune(shalom.VoiceOptions{OnlyMe: only})
		ch, err := v.Listen(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for tr := range ch {
			if tr.Dropped != "" {
				t.Logf("only=%v dropped %q", only, tr.Dropped)
			}
			if tr.Final && tr.Text != "" {
				t.Logf("only=%v doubt=%v %q", only, tr.Doubt, tr.Text)
				out = append(out, strings.ToLower(tr.Text))
			}
		}
		return out
	}
	if all := hear(false); len(all) < 6 {
		t.Errorf("everybody: %d sentences", len(all))
	}
	mine := hear(true)
	for _, s := range mine {
		if strings.Contains(s, "ice cream") || strings.Contains(s, "table") || strings.Contains(s, "daddy") {
			t.Errorf("somebody else got through: %q", s)
		}
	}
	if len(mine) < 5 || !strings.Contains(mine[0], "run the tests again") || !strings.Contains(mine[len(mine)-1], "go ahead") {
		t.Errorf("he did not get through: %q", mine)
	}
	if err := teach.Forget(); err != nil || teach.Extras().Learned != "" {
		t.Error(err)
	}
}

func TestSpeakers(t *testing.T) {
	have := os.Getenv("ASKSHALOM_VOICE_MODELS")
	if have == "" {
		t.Skip("ASKSHALOM_VOICE_MODELS is not set")
	}
	v := New(have, nil, nil)
	defer v.Close()
	for i, s := range []string{"Hi.", "Reviewer finished the pipeline report.", "It's still open and waiting for your next message."} {
		t0 := time.Now()
		x, rate, err := v.k.say(s, "heart")
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%d: %v for %.1f s of speech", i, time.Since(t0).Round(time.Millisecond), float64(len(x))/float64(rate))
	}
}

func TestInstallMine(t *testing.T) {
	if os.Getenv("ASKSHALOM_TEST_DOWNLOAD") == "" {
		t.Skip("ASKSHALOM_TEST_DOWNLOAD is not set")
	}
	v := New(os.Getenv("ASKSHALOM_TEST_DOWNLOAD"), nil, nil)
	last := 0
	if err := v.InstallExtra(context.Background(), "mine", func(p int) { last = p }); err != nil || last != 100 || v.Extras().MineMB != 0 {
		t.Fatal(err, last, v.Extras().MineMB)
	}
}

func TestLeftOut(t *testing.T) {
	for _, c := range [][3]string{
		{"Run the tests. Daddy, look at this!", "Run the tests", "Daddy, look at this!"},
		{"Daddy look run the tests again", "Run the tests again.", "Daddy look"},
		{"Can I have ice cream?", "", "Can I have ice cream?"},
		{"Run the tests.", "Run the tests", ""},
	} {
		if got := leftOut(c[0], c[1]); got != c[2] {
			t.Errorf("%q without %q: %q, want %q", c[0], c[1], got, c[2])
		}
	}
}
