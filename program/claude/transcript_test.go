package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dlebee/ask-shalom-poc/session"
)

const file = `{"type":"mode","mode":"default"}
{"type":"user","message":{"role":"user","content":"fix the tests"}}
{"type":"user","isMeta":true,"message":{"role":"user","content":"a note"}}
{"type":"user","message":{"role":"user","content":"<command-name>/model</command-name>"}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hm"}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Running them.\n"}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"Bash","input":{"command":"go test ./..."}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"ok"}]}}
{"type":"assistant","isSidechain":true,"message":{"role":"assistant","content":[{"type":"text","text":"subagent"}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"TodoWrite","input":{}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"text","text":"thanks"}]}}
{"type":"assistant","message":{"role":"assis`

// Runs the real command (sh and jq) on a session file.
func TestTranscript(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("no jq")
	}
	d := t.TempDir()
	if err := os.MkdirAll(filepath.Join(d, "projects", "-w"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "projects", "-w", "id-1.jsonl"), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", d)
	argv := Program{}.Transcript("id-1")
	out, err := exec.Command(argv[0], argv[1:]...).Output()
	if err != nil {
		t.Fatal(err)
	}
	want := []session.Message{
		{Role: "you", Text: "fix the tests"}, {Role: "agent", Text: "Running them."},
		{Role: "tool", Text: "Bash: go test ./..."}, {Role: "tool", Text: "TodoWrite"}, {Role: "you", Text: "thanks"},
	}
	if got := (Program{}).ParseTranscript(string(out)); !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	argv = Program{}.Transcript("missing")
	if exec.Command(argv[0], argv[1:]...).Run() == nil {
		t.Error("a missing file must fail")
	}
}
