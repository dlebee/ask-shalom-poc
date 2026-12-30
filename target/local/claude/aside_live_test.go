package claude

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// TestAsideForReal asks a throwaway session on the side, and looks that nothing of it is left in there.
func TestAsideForReal(t *testing.T) {
	if os.Getenv("LOCAL_ASIDE") == "" {
		t.Skip("LOCAL_ASIDE=1 starts a throwaway Claude session (haiku)")
	}
	dir := here.Real(t.TempDir())
	cmd := exec.Command("claude", "-p", "--model", "haiku", "--output-format", "json", "We are painting a fence with ten boards. Six are painted, the other four wait for more paint. Reply only: ok")
	cmd.Dir, cmd.Env = dir, ownEnv()
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		ID string `json:"session_id"`
	}
	if json.Unmarshal(out, &r) != nil {
		var all []json.RawMessage
		_ = json.Unmarshal(out, &all)
		_ = json.Unmarshal(all[len(all)-1], &r)
	}
	cl := newClaude()
	file := transcript(cl.home, r.ID)
	if r.ID == "" || file == "" {
		t.Fatalf("no session: %.300s", out)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(file)) }) // that folder's only
	cl.temp, cl.desktop = nil, filepath.Join(dir, "desktop")
	at := filepath.Join(cl.desktop, "a", "b")
	if err := os.MkdirAll(at, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"sessionId": "local_1", "cliSessionId": r.ID, "title": "Throwaway aside test", "cwd": dir, "model": "haiku"})
	if err := os.WriteFile(filepath.Join(at, "local_1.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(file)
	start := time.Now()
	says, err := (&client{c: cl}).Aside(t.Context(), "Throwaway aside test", "How far is the fence, and what are we waiting for?")
	t.Logf("%v: %q %v", time.Since(start).Round(100*time.Millisecond), says, err)
	if err != nil || !strings.Contains(strings.ToLower(says), "paint") {
		t.Fail()
	}
	after, _ := os.ReadFile(file)
	if files, _ := filepath.Glob(filepath.Join(filepath.Dir(file), "*.jsonl")); string(after) != string(before) || len(files) != 1 {
		t.Fatalf("it left something: %d files", len(files))
	}
}
