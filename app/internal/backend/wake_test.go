package backend_test

import (
	"strings"
	"testing"
	"time"
)

// TestWakeWord: with it on, a quiet call does nothing until Shalom is called, and stays on.
func TestWakeWord(t *testing.T) {
	b, v, _ := setup(t)
	s := b.Info().Settings.Voice
	s.Word, s.Awake = true, 1
	if _, err := b.SetVoice(s); err != nil {
		t.Fatal(err)
	}
	if err := b.StartListening("call", nil); err != nil {
		t.Fatal(err)
	}
	defer b.StopVoice()
	phase := func(want string) {
		t.Helper()
		for range 80 {
			if b.Info().VoiceState.Phase == want {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("%s, not %s", b.Info().VoiceState.Phase, want)
	}
	chat := func() int { return len(b.Chat()) }
	phase("waiting")
	n := chat()
	v.hear("Is dinner", false)
	v.hear("Is dinner ready? Is anything waiting on me?", true)
	time.Sleep(700 * time.Millisecond)
	if chat() != n || len(v.all()) != 0 || b.Info().VoiceState.Mode != "call" {
		t.Fatal("it listened", b.Chat(), v.all())
	}
	v.hear("Ask Shalom", false)
	v.hear("Ask Shalom, is anything waiting on me?", true)
	if got := v.wait(t, 1); !strings.Contains(got, "reviewer") {
		t.Fatal(got)
	}
	if got := b.Chat()[n].Text; got != "is anything waiting on me?" {
		t.Fatal(got)
	}
	v.hear("and is anything waiting on me now?", true) // soon after, without the word
	v.wait(t, 2)
	phase("waiting")
	v.hear("Hey Shalom.", true)
	if got := v.wait(t, 3); got != "Yes?" {
		t.Fatal(got)
	}
	v.hear("is anything waiting on me?", true)
	v.wait(t, 4)
	phase("waiting")
	b.ResumeCall()
	phase("listening")
}
