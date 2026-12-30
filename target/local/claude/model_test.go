package claude

import (
	"os"
	"path/filepath"
	"testing"
)

// TestModel: the model is the one that gave the last answer, not Claude Code's own words nor a sub-agent's.
func TestModel(t *testing.T) {
	f := filepath.Join(t.TempDir(), "x.jsonl")
	line := func(kind, id, more string) string {
		return `{"type":"` + kind + `","uuid":"` + id + `","timestamp":"2026-12-30T08:00:00Z",` + more + "}\n"
	}
	s := line("assistant", "a", `"effort":"medium","message":{"model":"claude-opus-5-6","usage":{"input_tokens":2,"cache_creation_input_tokens":8,"cache_read_input_tokens":90}}`) +
		line("assistant", "b", `"isSidechain":true,"message":{"model":"claude-haiku-5-5"}`) +
		line("assistant", "c", `"message":{"model":"<synthetic>"}`) +
		line("user", "d", `"message":{"content":"hi"}`)
	if err := os.WriteFile(f, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	defer func() { // Claude Code's notes on /model come last, and aren't the user's words
		s := line("assistant", "e", `"effort":"low","message":{"model":"claude-haiku-5-5","content":[{"type":"text","text":"done"}]}`) +
			line("user", "f", `"message":{"content":"<command-name>/model</command-name>"}`) +
			line("user", "g", `"message":{"content":[{"type":"text","text":"<local-command-stdout>Set model</local-command-stdout>"}]}`)
		if err := os.WriteFile(f, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := lastIn(f, int64(len(s))); got.id != "e" || !got.ends || got.model != "claude-haiku-5-5 (low)" {
			t.Fatalf("%+v", got)
		}
	}()
	if got := lastIn(f, int64(len(s))); got.id != "d" || got.model != "claude-opus-5-6 (medium)" || got.used != 100 {
		t.Fatalf("%+v", got)
	}
}

func TestShown(t *testing.T) {
	for _, x := range [][4]string{ // picked model, effort, the last answer's, shown
		{"opus", "high", "claude-opus-5-6 (medium)", "claude-opus-5-6 (high)"},
		{"opus", "", "claude-opus-5-6 (medium)", "claude-opus-5-6 (medium)"},
		{"sonnet", "low", "claude-opus-5-6 (medium)", "sonnet (low)"},
		{"default", "max", "claude-opus-5-6 (medium)", "claude-opus-5-6 (max)"},
		{"default", "", "claude-opus-5-6 (medium)", "claude-opus-5-6 (medium)"},
		{"haiku", "", "claude-haiku-5-5 (low)", "claude-haiku-5-5 (low)"},
	} {
		if got := (picked{Model: x[0], Effort: x[1]}).shown(x[2]); got != x[3] {
			t.Errorf("%v: %s", x, got)
		}
	}
}
