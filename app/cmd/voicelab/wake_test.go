package main

import "testing"

func TestWakeAndFarewell(t *testing.T) {
	for s, want := range map[string]bool{"Shalom. What is a pod?": true, "Hey shalom.": true, "Okay, so, Salom, are you there?": true, "Shalome": true,
		"The slalom race was long": false, "Show them the pane": false, "Yesterday I was talking a lot about Shalom": false, "": false} {
		if wakeWord.MatchString(s) != want {
			t.Errorf("wake %q", s)
		}
	}
	for s, want := range map[string]bool{"Bye, Shalom.": true, "Okay, goodbye": true, "Thanks, that's all for now.": true, "Bye": true, "Go by the pane": false,
		"Say goodbye to the old pods and restart them": false, "standby": false} {
		if farewell.MatchString(s) != want {
			t.Errorf("farewell %q", s)
		}
	}
}
