package router

import (
	"testing"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

func TestSized(t *testing.T) {
	asked := []shalom.Message{{Role: "user", Content: "Make an agent"}, {Role: "assistant", Content: "Go with the defaults, 2 CPUs and 4 GB, or change anything?"}}
	for _, c := range []struct {
		before []shalom.Message
		text   string
		want   bool
	}{
		{nil, "Let's try again and put a faster quen.", false},
		{nil, "Create an agent called quench with grok", false},
		{nil, "Create quench with the defaults", true},
		{nil, "Create quench with 8GB", true},
		{asked, "Yes, go ahead", true},
		{[]shalom.Message{{Role: "assistant", Content: "Nothing sent."}}, "Yes", false},
	} {
		if got := sized(c.before, c.text); got != c.want {
			t.Errorf("%q: %v", c.text, got)
		}
	}
}
