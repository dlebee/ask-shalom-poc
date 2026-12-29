package gptlive

import "testing"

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
