package grok

import (
	"slices"
	"testing"

	"github.com/dlebee/ask-shalom-poc/session"
)

func TestParseTranscript(t *testing.T) {
	// Printed by `grok export` 2.0.25, plus a second tool and a code block.
	got := Program{}.ParseTranscript("## User\n\ndownload the page\n\n## Tools\n\n- Execute: curl -s http://example.com -o out.html\n- Execute: cat <<X\n- not a tool? it is an item\n\n## Assistant\n\nDone:\n\n```md\n## User\n```\n\n## User\n\nsecond question\nwith lines\n")
	want := []session.Message{
		{Role: "you", Text: "download the page"},
		{Role: "tool", Text: "Execute: curl -s http://example.com -o out.html"},
		{Role: "tool", Text: "Execute: cat <<X"},
		{Role: "tool", Text: "not a tool? it is an item"},
		{Role: "agent", Text: "Done:\n\n```md\n## User\n```"},
		{Role: "you", Text: "second question\nwith lines"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	if m := (Program{}).ParseTranscript(""); len(m) != 0 {
		t.Fatalf("%q", m)
	}
}
