package local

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
	if got := lastIn(f, int64(len(s))); got.id != "d" || got.model != "claude-opus-5-6 (medium)" || got.used != 100 {
		t.Fatalf("%+v", got)
	}
}
