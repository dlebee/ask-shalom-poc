package local

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

// TestThisComputer lists this computer's own sessions: names, folders and states, nothing they say.
func TestThisComputer(t *testing.T) {
	if os.Getenv("LOCAL_LIST") == "" {
		t.Skip("LOCAL_LIST=1 lists the sessions of this computer")
	}
	c := &client{c: newClaude()}
	ss, err := c.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range ss {
		t.Logf("%-28s %-45s %s", s.Workspace, s.Name, s.State)
	}
	ws, err := c.Workspaces(t.Context())
	t.Log(err, ws)
}

// TestSendForReal gives words to a Claude session of its own, in a temporary folder, through the mod in
// $LOCAL_SEND, and reads the answers: while it is idle, and while it is still at work.
func TestSendForReal(t *testing.T) {
	mod := os.Getenv("LOCAL_SEND")
	if mod == "" {
		t.Skip("LOCAL_SEND is the folder of the Ask Shalom mod")
	}
	dir, mods := real(t.TempDir()), t.TempDir()
	t.Setenv("ASK_SHALOM_DIR", mods)
	if err := os.MkdirAll(filepath.Join(mods, "claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	const name = "shalom-send-test"
	cmd := exec.CommandContext(t.Context(), "claude", "-p", "--model", "haiku", "--name", name, "--plugin-dir", mod,
		"--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--strict-mcp-config")
	cmd.Dir = dir
	for _, e := range os.Environ() { // this test may run inside a Claude session itself
		if !strings.HasPrefix(e, "CLAUDE") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	in, _ := cmd.StdinPipe()
	log, _ := os.Create(filepath.Join(mods, "log"))
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c := &client{c: newClaude()}
	c.c.temp = nil // it is in a temporary folder
	id := ""
	defer func() {
		_ = in.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if p := transcript(c.c.home, id); id != "" && p != "" {
			_ = os.RemoveAll(filepath.Dir(p)) // of the temporary folder only
		}
		if t.Failed() {
			b, _ := os.ReadFile(log.Name())
			t.Logf("%s", b[max(0, len(b)-3000):])
		}
	}()
	say := func(text string) {
		_, _ = in.Write([]byte(`{"type":"user","message":{"role":"user","content":"` + text + `"}}` + "\n"))
	}
	wait := func(what string, ok func(session.Session, []session.Message) bool) {
		t.Helper()
		for began := time.Now(); time.Since(began) < 60*time.Second; time.Sleep(300 * time.Millisecond) {
			ss, err := c.List(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range ss {
				if s.Name != name {
					continue
				}
				if r, err := c.c.find(t.Context(), name); err == nil {
					id = r.id
				}
				chat, err := c.Chat(t.Context(), name)
				if err != nil {
					t.Fatal(err)
				}
				if ok(s, chat.Messages) {
					t.Logf("%s: %.1f s", what, time.Since(began).Seconds())
					return
				}
			}
		}
		t.Fatalf("%s: not in a minute", what)
	}
	last := func(m []session.Message) string {
		if len(m) == 0 {
			return ""
		}
		return m[len(m)-1].Text
	}
	say("Answer with the word ready.")
	wait("it receives", func(s session.Session, m []session.Message) bool {
		return s.State == "idle" && s.Note == "" && len(m) > 1
	})
	if err := c.Send(t.Context(), name, "Answer with only the word pomegranate."); err != nil {
		t.Fatal(err)
	}
	if ss, _ := c.List(t.Context()); !strings.Contains(names(ss), name+"@") || strings.Contains(names(ss), name+"@"+filepath.Base(dir)+":idle") {
		t.Fatal("idle right after it was given words")
	}
	idle := func(want string) func(session.Session, []session.Message) bool {
		return func(s session.Session, m []session.Message) bool {
			if s.State != "idle" {
				return false
			}
			if !strings.Contains(strings.ToLower(last(m)), want) {
				t.Fatalf("idle with another answer: %q", last(m))
			}
			return true
		}
	}
	wait("answered", idle("pomegranate"))
	say("Write 400 words about rivers.")
	wait("at work", func(s session.Session, _ []session.Message) bool { return s.State == "running" })
	if err := c.Send(t.Context(), name, "Answer with only the word tangerine."); err != nil {
		t.Fatal(err)
	}
	wait("answered after its work", idle("tangerine"))
	if m, _ := c.Chat(t.Context(), name); strings.Contains(m.Messages[len(m.Messages)-2].Text, "Heard by") {
		t.Fatalf("the mod's words show in the conversation: %q", m.Messages[len(m.Messages)-2].Text)
	}
}
