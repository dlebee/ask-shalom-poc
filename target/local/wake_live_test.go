package local

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

// TestWakeForReal goes on with a Claude session of its own, in a temporary folder, that nobody has open.
func TestWakeForReal(t *testing.T) {
	if os.Getenv("LOCAL_WAKE") == "" {
		t.Skip("LOCAL_WAKE=1 starts a throwaway Claude session (haiku)")
	}
	dir := real(t.TempDir())
	cmd := exec.Command("claude", "-p", "--model", "haiku", "--output-format", "json", "My code word is pomegranate. Reply only: ok")
	cmd.Dir = dir
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "CLAUDE") {
			cmd.Env = append(cmd.Env, e)
		}
	}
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
	mode := os.Getenv("LOCAL_WAKE_MODE") // auto: it shouldn't ask about the files, only its own question
	if mode == "" {
		mode = "default"
	}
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
	b, _ := json.Marshal(map[string]any{"sessionId": "local_1", "cliSessionId": r.ID, "title": "Throwaway wake test", "cwd": dir, "model": "haiku", "permissionMode": mode})
	if err := os.WriteFile(filepath.Join(at, "local_1.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	c := &client{c: cl}
	now := func() (s session.Session) {
		ss, err := c.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, x := range ss {
			if x.Name == "Throwaway wake test" {
				s, n = x, n+1
			}
		}
		if n != 1 {
			t.Fatalf("listed %d times", n)
		}
		return s
	}
	if s := now(); s.State != session.Asleep {
		t.Fatalf("%+v", s)
	}
	for _, x := range [][2]string{{"What is my code word? One word.", "pomegranate"}, {"With Bash, one after the other, whatever happens: touch made.txt , then in a second, separate call touch not.txt . Then ask me with AskUserQuestion: red or blue? Last, say only the colour.", "blue"}} {
		start := time.Now()
		if err := c.Send(t.Context(), "Throwaway wake test", x[0]); err != nil {
			t.Fatal(err)
		}
		if s := now(); s.State != "running" {
			t.Fatalf("%+v", s)
		}
		s := now()
		for ; (s.State == "running" || s.State == "needs-you") && time.Since(start) < 50*time.Second; s = now() {
			if s.State == "needs-you" {
				t.Log(s.Ask)
				var err error
				if strings.Contains(s.Ask, "(") {
					err = c.Send(t.Context(), s.Name, "blue")
				} else {
					err = c.Answer(t.Context(), s.Name, strings.Contains(s.Ask, "made.txt"))
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			time.Sleep(200 * time.Millisecond)
		}
		chat, _ := c.Chat(t.Context(), "Throwaway wake test")
		last := chat.Messages[len(chat.Messages)-1].Text
		t.Logf("%v: %s, note %q, answer %q", time.Since(start).Round(100*time.Millisecond), s.State, s.Note, last)
		if s.State != "idle" || !strings.Contains(strings.ToLower(last), x[1]) {
			t.Fail()
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "made.txt")); err != nil {
		t.Error("approved, not done:", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "not.txt")); err == nil && mode != "auto" {
		t.Error("declined, but done")
	}
}
