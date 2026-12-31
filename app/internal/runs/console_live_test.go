package runs

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
	"github.com/dlebee/ask-shalom-poc/target/local/claude"
)

// TestConsoleForReal: a session of Ask Shalom's in its console, with a / command; then the same one in a terminal of the user's,
// from which it is taken over.
func TestConsoleForReal(t *testing.T) {
	trusted := os.Getenv("LOCAL_CONSOLE")
	if trusted == "" {
		t.Skip("LOCAL_CONSOLE=<a folder Claude trusts> starts a throwaway Claude session")
	}
	dir, err := os.MkdirTemp(trusted, "throwaway-")
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	said := filepath.Join(home, ".claude", "projects", regexp.MustCompile(`[^a-zA-Z0-9]`).ReplaceAllString(dir, "-"))
	t.Cleanup(func() { _, _ = os.RemoveAll(dir), os.RemoveAll(said) })
	t.Setenv("ASK_SHALOM_DIR", filepath.Join(dir, "shalom"))
	c := claude.New().Sessions()
	const name = "Throwaway console"
	if _, err := c.Start(t.Context(), session.StartRequest{Name: name, Workspace: dir, Pick: &session.ModelPick{Model: "haiku"}, Prompt: "Say ok and nothing else."}); err != nil {
		t.Fatal(err)
	}
	until := func(what string, is func(session.Session) bool) {
		t.Helper()
		var last session.Session
		for start := time.Now(); time.Since(start) < 25*time.Second; time.Sleep(300 * time.Millisecond) {
			ss, err := c.List(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range ss {
				if s.Name == name {
					if last = s; is(s) {
						t.Logf("%s after %.1f s", what, time.Since(start).Seconds())
						return
					}
				}
			}
		}
		t.Fatalf("never %s: %+v", what, last)
	}
	until("answered", func(s session.Session) bool { return s.State == "idle" })

	var all All
	defer all.Close()
	screen := func(id string) string {
		r, _ := all.get(id)
		r.mu.Lock()
		defer r.mu.Unlock()
		return regexp.MustCompile(`\x1b\[[0-9;?>=]*[a-zA-Z]|\x1b\][^\x07]*\x07|\s+`).ReplaceAllString(string(r.out), "")
	}
	shows := func(id, what string) {
		t.Helper()
		for range 60 {
			if strings.Contains(screen(id), what) {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		s := screen(id)
		t.Fatalf("it doesn't show %q: %s", what, s[max(0, len(s)-600):])
	}
	id := ""
	start := func(dir, command string) (int, error) {
		var err error
		id, err = all.Start(dir, command, 100, 30)
		return all.PID(id), err
	}
	pid, err := c.(target.Consoler).Console(t.Context(), name, start)
	if err != nil || all.Of(pid) != id {
		t.Fatal(pid, err)
	}
	until("in its console", func(s session.Session) bool { return s.Console && s.Owner == session.InShalom && s.State == "idle" })
	shows(id, "automodeon")
	time.Sleep(time.Second)
	_ = all.Write(id, "/context")
	time.Sleep(500 * time.Millisecond)
	_ = all.Write(id, "\r")
	shows(id, "tokens")
	_ = all.Write(id, "Write 900 words about the sea.")
	time.Sleep(500 * time.Millisecond)
	_ = all.Write(id, "\r")
	until("at work in its console", func(s session.Session) bool { return s.Console && s.State == "running" })
	time.Sleep(time.Second)
	var in *target.ConsoleError
	if err := c.Stop(t.Context(), name); !errors.As(err, &in) || all.Of(in.PID) != id {
		t.Fatal("stop:", err)
	}
	_ = all.Write(id, "\x1b")
	until("stopped", func(s session.Session) bool { return s.Console && s.State == "idle" })
	if err := c.Send(t.Context(), name, "Say pineapple and nothing else."); err != nil {
		t.Fatal(err)
	}
	if all.Of(pid) != "" {
		t.Fatal("two at once")
	}
	until("answered here again", func(s session.Session) bool { return s.State == "idle" && !s.Console })

	file, _ := filepath.Glob(filepath.Join(said, "*.jsonl"))
	if len(file) != 1 {
		t.Fatal(file)
	}
	if _, err := start(dir, "claude --no-chrome --resume "+strings.TrimSuffix(filepath.Base(file[0]), ".jsonl")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(screen(id))
		}
	})
	until("in a terminal", func(s session.Session) bool {
		return s.Owner == session.InTerminal && s.Handover == session.CanHandOver && s.State == "idle"
	})
	if err := c.(target.Handover).TakeOver(t.Context(), name); err != nil {
		t.Fatal(err)
	}
	until("taken over", func(s session.Session) bool { return s.Owner == session.InShalom })
}
