package backend_test

import (
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
)

// "Stop" only makes it quiet: nothing is sent for it, and the call goes on.
func TestStopOnlySilences(t *testing.T) {
	b, v, _ := setup(t)
	v.slow = 20 * time.Second
	if err := b.StartListening("call", nil); err != nil {
		t.Fatal(err)
	}
	defer b.StopVoice()
	v.hear("anything waiting on me?", true)
	v.wait(t, 1)
	before := len(b.Chat())
	v.hear("Stop.", false)
	v.hear("Stop.", true)
	time.Sleep(1500 * time.Millisecond)
	v.mu.Lock()
	cut, spoken := len(v.cut), len(v.spoken)
	v.mu.Unlock()
	if cut != 1 || spoken != 1 || len(b.Chat()) != before {
		t.Fatalf("cut %d, spoken %d, chat %d then %d", cut, spoken, before, len(b.Chat()))
	}
	v.hear("anything waiting on me?", true)
	v.wait(t, 2)
}

// On a call with a session, asking how it stands sends it nothing. "Ask it" is answered on the side.
func TestStatusOnCall(t *testing.T) {
	b, v, state := setup(t)
	to := ref(t, b, "builder", "docs")
	if err := b.StartListening("call", to); err != nil {
		t.Fatal(err)
	}
	defer b.StopVoice()
	was := state("builder", "docs")
	v.hear("What is the status of this session?", true)
	if got := v.wait(t, 1); !strings.Contains(got, "docs") || state("builder", "docs") != was {
		t.Fatalf("%q, %s then %s", got, was, state("builder", "docs"))
	}
	v.hear("Ask the session what the status is.", true)
	for i := 0; ; i++ {
		if all := strings.Join(v.all(), "|"); strings.Contains(all, "nothing is blocking me") {
			break
		} else if i == 100 {
			t.Fatalf("%q", all)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if state("builder", "docs") != was {
		t.Fatal("it was given work")
	}
}

func TestMeant(t *testing.T) {
	b := backend.Seen("IPv6 on Starmesh nodes", "Website copy", "Orca integration", "Orca plugin release")
	for text, want := range map[string]string{
		"what is the status on starmesh node session":       "IPv6 on Starmesh nodes",
		"What's the status of the star mesh nodes session?": "IPv6 on Starmesh nodes",
		"ask the star mesh session what is left":            "IPv6 on Starmesh nodes",
		"how is the plugin session going":                   "Orca plugin release",
		"what is the status":                                "",
		"is the website session doing fine":                 "Website copy",
		"fix the website":                                   "",
	} {
		if _, got, ok := b.Meant(text); ok != (want != "") || ok && got != want {
			t.Errorf("%q: %q %v, want %q", text, got, ok, want)
		}
	}
}
