//go:build darwin

package localvoice

import (
	"context"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	go func() { os.Exit(m.Run()) }()
	mainLoop() // the synthesizer works on the main thread's run loop
}

func init() { runtime.LockOSThread() }

func noise(frames int, level float32) []float32 {
	out := make([]float32, frames*frameLen)
	for i := range out {
		out[i] = (rand.Float32()*2 - 1) * level
	}
	return out
}

// Speech is stood in for by loud noise; the room by quiet noise.
func TestPauseDetection(t *testing.T) {
	for _, room := range []float32{0.0002, 0.005, 0.02} {
		audio := slices.Concat(noise(100, room), noise(50, 0.3), noise(20, room), noise(50, 0.3), noise(60, room), noise(2, 0.3), noise(60, room))
		v, at := newVAD(), map[vadEvent][]int{}
		for i := 0; i < len(audio)/frameLen; i++ {
			if e := v.push(audio[i*frameLen : (i+1)*frameLen]); e != none {
				at[e] = append(at[e], i)
			}
		}
		// One sentence: 0.4 s of quiet inside it doesn't end it, 0.6 s after it does, a click starts nothing.
		if len(at[begin]) != 1 || len(at[end]) != 1 || at[begin][0] < 103 || at[begin][0] > 106 || at[end][0] < 248 || at[end][0] > 252 {
			t.Errorf("room %v: begin %v, end %v", room, at[begin], at[end])
		}
	}
}

func TestSentences(t *testing.T) {
	got := sentences("The tests passed. Go 1.27.5 is fine!\nAnything else?")
	if !slices.Equal(got, []string{"The tests passed.", "Go 1.27.5 is fine!", "Anything else?"}) {
		t.Fatalf("%q", got)
	}
}

// say makes a 16 kHz recording of text, as the microphone would hear it.
func say(t *testing.T, name, voice, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name+".wav")
	if out, err := exec.Command("say", "-v", voice, "-o", p, "--data-format=LEI16@16000", text).CombinedOutput(); err != nil {
		t.Skipf("say: %v %s", err, out)
	}
	return p
}

func silence(t *testing.T, seconds float64) string {
	p := filepath.Join(t.TempDir(), "quiet.wav")
	os.WriteFile(p, wavBytes(noise(int(seconds*50), 0.001), Rate), 0o600)
	return p
}

// The whole hearing path with a file in the microphone's place. Needs whisper-server and the models
// in $SHALOM_VOICE_MODELS.
func TestListen(t *testing.T) {
	dir := os.Getenv("SHALOM_VOICE_MODELS")
	if runtime.GOOS != "darwin" || dir == "" {
		t.Skip("SHALOM_VOICE_MODELS isn't set")
	}
	one, two := say(t, "one", "Samantha", "Ask builder to add a health check endpoint."), say(t, "two", "Daniel", "Tell reviewer why the kubeconfig is missing.")
	src := FileSource{Paths: []string{silence(t, 1), one, silence(t, 1.5), two, silence(t, 1.5)}}
	v := New(dir, src, FilePlayer{Dir: t.TempDir()})
	defer v.Close()
	v.Hint([]string{"builder", "reviewer"})
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	ch, err := v.Listen(ctx)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	var finals []string
	partials := 0
	for tr := range ch {
		t.Logf("%6d ms final=%v %q", time.Since(start).Milliseconds(), tr.Final, tr.Text)
		if !tr.Final {
			partials++
			continue
		}
		finals = append(finals, strings.ToLower(tr.Text))
		if len(finals) == 2 {
			cancel()
		}
	}
	want := []string{"ask builder to add a health check endpoint.", "tell reviewer why the kubeconfig is missing."}
	if !slices.Equal(finals, want) || partials < 4 {
		t.Fatalf("finals %q, %d partials", finals, partials)
	}
}

// Letting go of push to talk in the middle of a sentence still gives its words; a room gives none.
func TestLetGo(t *testing.T) {
	dir := os.Getenv("SHALOM_VOICE_MODELS")
	if runtime.GOOS != "darwin" || dir == "" {
		t.Skip("SHALOM_VOICE_MODELS isn't set")
	}
	v := New(dir, FileSource{Paths: []string{silence(t, 0.3), say(t, "one", "Samantha", "Ask builder to run the tests")}}, nil)
	defer v.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ch, err := v.Listen(ctx)
	if err != nil {
		t.Fatal(err)
	}
	last := ""
	for tr := range ch {
		if tr.Final {
			last = tr.Text
		}
	}
	if !strings.HasPrefix(strings.ToLower(last), "ask builder to run") {
		t.Fatalf("%q", last)
	}
}

func TestSpeakStopsAtOnce(t *testing.T) {
	dir := t.TempDir()
	v := New(dir, FileSource{}, FilePlayer{Dir: dir})
	ctx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	var cut time.Time
	time.AfterFunc(2*time.Second, func() { cut = time.Now(); cancel() })
	err := v.Speak(ctx, "This is a long answer that goes on for quite a while so that there is time to interrupt it. And here is more. And more.")
	if err == nil || time.Since(cut) > 100*time.Millisecond {
		t.Fatalf("stopped %v after the cut, %v after the start: %v", time.Since(cut), time.Since(start), err)
	}
	t.Logf("silent %v after the cut", time.Since(cut))
	if m, _ := filepath.Glob(dir + "/spoken-*-cut.wav"); len(m) != 1 {
		t.Fatalf("clips: %v", m)
	}
}

func TestSayFallback(t *testing.T) {
	dir := t.TempDir()
	v := New(dir, FileSource{}, FilePlayer{Dir: dir})
	v.slow = true
	start := time.Now()
	if err := v.Speak(t.Context(), "All good."); err != nil || time.Since(start) > 6*time.Second {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
	if m, _ := filepath.Glob(dir + "/spoken-*.wav"); len(m) != 1 {
		t.Fatalf("clips: %v", m)
	}
}

func TestSynthesizerIsQuick(t *testing.T) {
	v := New(t.TempDir(), FileSource{}, FilePlayer{Dir: t.TempDir()})
	for i, s := range []string{"Hi.", "The tests passed.", "Reviewer needs you. May it run curl?"} {
		start := time.Now()
		if err := v.toWAV(t.Context(), s, filepath.Join(t.TempDir(), "x.wav")); err != nil || v.slow {
			t.Fatalf("%v, fell back to say: %v", err, v.slow)
		}
		t.Logf("%q in %v", s, time.Since(start))
		if i > 0 && time.Since(start) > 500*time.Millisecond {
			t.Errorf("too slow")
		}
	}
}
