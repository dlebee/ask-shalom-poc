package cli

import (
	"reflect"
	"testing"

	"github.com/dlebee/ask-shalom-poc/session"
)

func TestCursorModels(t *testing.T) {
	got := parseCursorModels(`Available models

auto - Auto (default)
grok-4.7-low - Grok 4.7 Low
grok-4.7-low-fast - Grok 4.7 Low Fast` + "\u200b\u200b" + `
grok-4.7-medium - Grok 4.7 Medium
gpt-5.2 - GPT-5.2
gpt-5.2-fast - GPT-5.2 Fast
gpt-5.2-xhigh - GPT-5.2 Extra High
claude-opus-5-thinking-high - Claude Opus 5 1M Thinking
gemini-3-flash - Gemini 3 Flash

Tip: use --model <id> (or /model <id> in interactive mode) to switch, e.g. --model 'x - y'.
`)
	want := []session.Model{
		{ID: "claude-opus-5-thinking-high", Name: "Claude Opus 5 1M Thinking"},
		{ID: "gpt-5.2", Name: "GPT-5.2", Efforts: []string{"fast", "xhigh"}},
		{ID: "gemini-3-flash", Name: "Gemini 3 Flash"},
		{ID: "grok-4.7-medium", Name: "Grok 4.7", Efforts: []string{"low", "low-fast", "medium"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	for _, c := range [][3]string{{"grok-4.7-medium", "low-fast", "grok-4.7-low-fast"}, {"gpt-5.2", "xhigh", "gpt-5.2-xhigh"}, {"gpt-5.2", "fast", "gpt-5.2-fast"}} {
		if g := WithEffort(c[0], c[1]); g != c[2] {
			t.Errorf("%s at %s: %s", c[0], c[1], g)
		}
	}
}

func TestParseFirstCall(t *testing.T) {
	m, err := Parse(`{"tool": "session_status", "arguments": {"agent": "docs"}}{"tool": "read_output", "arguments": {}}`)
	if err != nil || len(m.ToolCalls) != 1 || m.ToolCalls[0].Name != "session_status" {
		t.Errorf("%+v %v", m, err)
	}
}

func TestParseSeveral(t *testing.T) {
	m, err := Parse("Sure:\n" + `[{"tool": "send_to_session", "arguments": {"agent": "docs"}}, {"tool": "show_pane"}, {"tool": "send_to_session", "arguments": {"agent": "docs"}}]`)
	if err != nil || len(m.ToolCalls) != 2 || m.ToolCalls[0].Arguments["agent"] != "docs" || m.ToolCalls[1].Name != "show_pane" || m.ToolCalls[0].ID == m.ToolCalls[1].ID {
		t.Errorf("%+v %v", m, err)
	}
	if m, _ := Parse(`{"reply": "Pick one: [{a}]"}`); m.Content != "Pick one: [{a}]" {
		t.Errorf("%+v", m)
	}
}
