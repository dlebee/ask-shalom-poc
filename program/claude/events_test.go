package claude

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/session"
)

func TestEvents(t *testing.T) {
	for text, want := range map[string]session.Message{
		"<side-sessions-event>None of them is working. Start nothing.</side-sessions-event>": {Role: session.RoleNote, Text: events["side-sessions-event"]},
		"we can support this <side-sessions-event>x</side-sessions-event>":                   {Role: session.RoleYou, Text: "we can support this <side-sessions-event>x</side-sessions-event>"},
		"<b>is this bold?</b>": {Role: session.RoleYou, Text: "<b>is this bold?</b>"},
		"<artifact-view-context artifact=\"1\">\n{}\n</artifact-view-context>\n\nmove it": {Role: session.RoleYou, Text: "move it"},
		"look:\n<pasted_content id=\"a1\">\nline\n</pasted_content id=\"a1\">":            {Role: session.RoleYou, Text: "look:\n\nline"},
		"<task-notification>\n<summary>done</summary>\n</task-notification>":              {},
	} {
		b, _ := json.Marshal(session.Message{Role: session.RoleYou, Text: text})
		got := append(Program{}.ParseTranscript(string(b)), session.Message{})[0]
		if got.Role != want.Role || strings.TrimSpace(got.Text) != want.Text {
			t.Errorf("%q: %+v", text, got)
		}
	}
}
