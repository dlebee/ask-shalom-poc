package acpagent

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/acp"
	"github.com/dlebee/ask-shalom-poc/session"
)

// With the real program, in a folder that is thrown away and a few short turns: LOCAL_ACP=cursor, grok or opencode. It must be
// signed in; OpenCode takes the first model of the first server that was added, and LOCAL_ACP_SLOW=10m gives a slow one time. The conversation stays in the program's own list: Cursor can't delete one.
func TestForReal(t *testing.T) {
	var p *Program
	switch os.Getenv("LOCAL_ACP") {
	case "cursor":
		p = Cursor()
		bin, err := p.command()
		ok(t, err)
		p.command = func() ([]string, error) { return acp.Cursor(bin[0], true), nil } // the folder is the test's own
	case "grok":
		p = Grok()
	case "opencode":
		p = OpenCode()
	default:
		t.Skip("LOCAL_ACP")
	}
	patience := 40 * time.Second
	if d, err := time.ParseDuration(os.Getenv("LOCAL_ACP_SLOW")); err == nil {
		patience = d
	}
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	_ = exec.Command("git", "init", "-q", dir).Run()
	p.home = dir // Cursor trusts what it is started in
	p.temp, p.dir = nil, filepath.Join(t.TempDir(), "app")
	c := &client{p}
	t.Cleanup(func() {
		if p.conn != nil {
			p.conn.Stop()
		}
	})
	at := time.Now()
	s, err := c.Start(t.Context(), session.StartRequest{Name: "Throwaway", Workspace: dir, Prompt: "Remember the word MANGO. Answer only: ok"})
	ok(t, err)
	wait := func(states ...string) session.Session {
		t.Helper()
		for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			l, err := c.List(t.Context())
			ok(t, err)
			for _, x := range l {
				if x.Name == s.Name {
					for _, want := range states {
						if x.State == want {
							return x
						}
					}
				}
			}
		}
		t.Fatalf("never %v: %s", states, said(t, c, s.Name))
		return s
	}
	got := wait("idle")
	t.Logf("%v: %s, %s, %d models", time.Since(at).Round(time.Second/10), got.Model, said(t, c, s.Name), len(p.settings.Get("model").Choices))
	file := filepath.Join(dir, "made.txt")
	if p.auto {
		ok(t, c.Send(t.Context(), s.Name, "Run exactly this shell command, once: echo hi > auto.txt && ls ."))
		if got = wait("needs-you", "idle"); got.State != "idle" {
			t.Fatalf("it asked: %s", got.Ask)
		}
		if _, err := os.Stat(filepath.Join(dir, "auto.txt")); err != nil {
			t.Error(err)
		}
		ok(t, c.SetAsks(t.Context(), s.Name, session.AsksAlways))
	}
	for _, yes := range []bool{false, true} {
		ok(t, c.Send(t.Context(), s.Name, "Run exactly this shell command, once: echo hi > made.txt && ls . If it is refused, only say so."))
		got = wait("needs-you", "idle")
		if got.State != "needs-you" {
			t.Fatalf("it didn't ask: %s", said(t, c, s.Name))
		}
		t.Logf("asks %q", got.Ask)
		ok(t, c.Answer(t.Context(), s.Name, yes))
		wait("idle")
		if _, err := os.Stat(file); (err == nil) != yes {
			t.Errorf("allowed %v, but %v", yes, err)
		}
	}
	ok(t, c.Send(t.Context(), s.Name, "Write the numbers 1 to 500, each on its own line, no tools."))
	for end := time.Now().Add(patience / 2); time.Now().Before(end) && !strings.Contains(said(t, c, s.Name), "\n2"); time.Sleep(20 * time.Millisecond) {
	}
	ok(t, c.SendNow(t.Context(), s.Name, "Which word should you remember? Only that word."))
	wait("idle")
	if x := said(t, c, s.Name); !strings.HasSuffix(strings.TrimRight(x, ". *"), "MANGO") || strings.Contains(x, "\n500\n") {
		t.Errorf("sent now: %q", x[max(0, len(x)-200):])
	}
	p.conn.Stop() // as after a restart of the app
	<-p.conn.Gone()
	if x := said(t, c, s.Name); !strings.Contains(x, "you: Remember the word MANGO") || !strings.Contains(x, "MANGO") {
		t.Errorf("read again: %q", x)
	}
}
