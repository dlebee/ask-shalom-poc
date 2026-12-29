package localvoice

import "testing"

func TestMade(t *testing.T) {
	for s, want := range map[string]bool{
		"Thanks for watching!": true, "Thank you so much for watching.": true, "Please subscribe to my channel.": true, "Subtitles by the community": true,
		"Thank you.": false, "Thanks for watching the build, now merge it.": false, "Subscribe the reviewer to the build": false, "Captions are broken": false,
	} {
		if made.MatchString(s) != want {
			t.Errorf("%q: want %v", s, want)
		}
	}
}
