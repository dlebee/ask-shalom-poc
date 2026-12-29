package gptlive

import (
	"testing"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

func TestRequest(t *testing.T) {
	for item, want := range map[string]struct {
		text  string
		doubt bool
	}{
		`{"type":"handoff_request","input_transcript":"What is the reviewer doing right now","active_transcript":[{"role":"assistant","text":" OK."},{"role":"user","text":" What is the reviewer doing right now?"}]}`: {"What is the reviewer doing right now", false},
		`{"type":"handoff_request","input_transcript":"Yes, delete it","active_transcript":[{"role":"assistant","text":"Delete it, yes or no?"},{"role":"user","text":"Hm."}]}`:                                         {"Yes, delete it", true},
		`{"type":"message","input_transcript":"x"}`: {"", false},
	} {
		if text, doubt := request([]byte(item)); text != want.text || doubt != want.doubt {
			t.Errorf("%s: %q %v", item, text, doubt)
		}
	}
	for s, want := range map[string]bool{"Shalom, what's up?": true, "Hey Shalom": true, "The slalom race": false, "I told them that Shalom is nice": false} {
		if wakeWord.MatchString(s) != want {
			t.Errorf("wake %q", s)
		}
	}
}

// Muted, a call that hangs up for the silence waits, also where it would end; Resume goes on with what is said after.
func TestResume(t *testing.T) {
	ended, phases := false, []string{}
	l := &Live{}
	k := &call{stop: func() { ended = true }, muted: &l.muted, p: phone{more: make(chan struct{})}}
	k.State = func(s shalom.LiveState) { phases = append(phases, s.Phase) }
	l.now = k
	k.set(k.ring)
	k.p.add(make([]float32, 500))
	l.Mute(true)
	k.set(k.down)
	if ended || k.st.Phase != "waiting" {
		t.Fatal("it ended while muted")
	}
	l.Mute(false)
	l.Resume()
	l.Resume() // twice is once
	if !k.st.On || k.st.Ring != 2 || k.p.start != 500 {
		t.Errorf("%+v from %d", k.st, k.p.start)
	}
	k.set(k.down)
	if !ended {
		t.Error("not muted, and without the wake word, it waits")
	}
	if got := len(phases); got != 4 {
		t.Error(phases)
	}
}
