package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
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
		t.Logf("%v %s  %-28s %-45s %s", s.Waiting != "", s.Active.Local().Format("01-02 15:04"), s.Workspace, s.Name, s.State)
		if len(s.WaitsOn) > 0 {
			t.Logf("waits: %s -> %v", s.Name, s.WaitsOn)
		}
		if len(s.Helpers) > 0 {
			t.Logf("sub-agents of %s: %d", s.Name, len(s.Helpers))
		}
	}
	ws, err := c.Workspaces(t.Context())
	t.Log(err, ws)
}

// throwaway starts a Claude session in dir, a temporary folder, and removes all of it at the end.
func throwaway(t *testing.T, c *client, name, dir string, args ...string) (io.Writer, int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "claude", append([]string{"-p", "--model", "haiku", "--name", name,
		"--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--strict-mcp-config"}, args...)...)
	cmd.Dir = dir
	for _, e := range os.Environ() { // this test may run inside a Claude session itself
		if !strings.HasPrefix(e, "CLAUDE") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	in, _ := cmd.StdinPipe()
	log, _ := os.Create(filepath.Join(t.TempDir(), "log"))
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	id, stop := "", make(chan struct{})
	go func() { // its id, to find its file at the end
		for {
			select {
			case <-stop:
				return
			case <-time.After(300 * time.Millisecond):
			}
			if r, err := c.c.find(context.Background(), name); err == nil {
				id = r.id
				<-stop
				return
			}
		}
	}()
	t.Cleanup(func() {
		stop <- struct{}{}
		_ = in.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if p := transcript(c.c.home, id); id != "" && p != "" {
			_ = os.RemoveAll(filepath.Dir(p)) // of the temporary folder only
		}
		if t.Failed() {
			b, _ := os.ReadFile(log.Name())
			t.Logf("%s: %s", name, b[max(0, len(b)-1500):])
		}
	})
	return in, cmd.Process.Pid
}

// TestSendForReal gives words to a Claude session of its own, in a temporary folder, through the mod in
// $LOCAL_SEND, and reads the answers: while it is idle, and while it is still at work.
func TestSendForReal(t *testing.T) {
	mod := os.Getenv("LOCAL_SEND")
	if mod == "" {
		t.Skip("LOCAL_SEND is the folder of the Ask Shalom mod")
	}
	dir, mods := here.Real(t.TempDir()), t.TempDir()
	t.Setenv("ASK_SHALOM_DIR", mods)
	if err := os.MkdirAll(filepath.Join(mods, "claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	const name = "shalom-send-test"
	c := &client{c: newClaude()}
	c.c.temp = nil // it is in a temporary folder
	in, _ := throwaway(t, c, name, dir, "--plugin-dir", mod)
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

// TestMain is also Claude Desktop's session tools, as far as the mod uses them, for TestRelayForReal.
func TestMain(m *testing.M) {
	dir := os.Getenv("LOCAL_DESKTOP")
	if dir == "" {
		os.Exit(m.Run())
	}
	type args struct {
		ID      string `json:"session_id,omitempty"`
		Message string `json:"message,omitempty"`
		Limit   int    `json:"limit,omitempty"`
	}
	row := func(id string) map[string]any {
		if id == "self" {
			return map[string]any{"sessionId": "local_relay", "title": "relay"}
		}
		b, _ := os.ReadFile(filepath.Join(dir, "target")) // its pid and state
		var pid int
		var state string
		_, _ = fmt.Sscan(string(b), &pid, &state)
		return map[string]any{"sessionId": "local_target", "title": "target", "cwd": dir, "live": true, "pid": pid, "state": state, "lastActivityAt": time.Now().UTC().Format(time.RFC3339)}
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "ccd_session_mgmt", Version: "1"}, nil)
	for _, name := range []string{"get_session", "list_sessions", "send_message", "list_events"} {
		mcp.AddTool(srv, &mcp.Tool{Name: name, Description: name}, func(_ context.Context, _ *mcp.CallToolRequest, a args) (*mcp.CallToolResult, any, error) {
			f, _ := os.OpenFile(filepath.Join(dir, "calls"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			_, _ = fmt.Fprintln(f, name)
			_ = f.Close()
			var out any = row(a.ID)
			switch name {
			case "list_sessions":
				out = []any{row("")}
			case "send_message":
				if err := os.WriteFile(filepath.Join(dir, "message"), []byte(a.Message), 0o600); err != nil {
					return nil, nil, err
				}
			}
			b, _ := json.Marshal(out)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil, nil
		})
	}
	_ = srv.Run(context.Background(), &mcp.StdioTransport{})
	os.Exit(0)
}

// TestRelayForReal gives words to a session without the mod, through a second one that passes them on. Both
// are real Claude sessions of this test's; only Claude Desktop, between them, is made up (TestMain).
func TestRelayForReal(t *testing.T) {
	mod := os.Getenv("LOCAL_SEND")
	if mod == "" {
		t.Skip("LOCAL_SEND is the folder of the Ask Shalom mod")
	}
	mods, desk := t.TempDir(), here.Real(t.TempDir())
	if err := os.MkdirAll(filepath.Join(mods, "claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ASK_SHALOM_DIR", mods)
	c := &client{c: newClaude()}
	c.c.temp = nil
	in, pid := throwaway(t, c, "shalom-target-test", here.Real(t.TempDir()))
	is := func(state string) {
		if err := os.WriteFile(filepath.Join(desk, "target"), fmt.Appendf(nil, "%d %s", pid, state), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	is("idle")
	conf, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"ccd_session_mgmt": map[string]any{"command": os.Args[0], "env": map[string]string{"LOCAL_DESKTOP": desk}}}})
	relay, _ := throwaway(t, c, "shalom-relay-test", here.Real(t.TempDir()), "--plugin-dir", mod, "--mcp-config", string(conf))
	write := func(w io.Writer, text string) {
		b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}})
		_, _ = w.Write(append(b, '\n'))
	}
	write(in, "Answer with the word ready.")
	write(relay, "/shalom relay")
	target := func() (s session.Session) {
		ss, err := c.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range ss {
			if x.Name == "shalom-target-test" {
				s = x
			}
		}
		return s
	}
	wait := func(what string, ok func() bool) {
		t.Helper()
		began := time.Now()
		for ; time.Since(began) < 25*time.Second; time.Sleep(200 * time.Millisecond) {
			if ok() {
				t.Logf("%s: %.1f s", what, time.Since(began).Seconds())
				return
			}
		}
		calls, _ := os.ReadFile(filepath.Join(desk, "calls"))
		t.Fatalf("%s: never. It is %+v; the mod called %q", what, target(), calls)
	}
	wait("it receives", func() bool { s := target(); return s.State == "idle" && s.Note == "" })
	if err := c.Send(t.Context(), "shalom-target-test", "Answer with only the word pomegranate."); err != nil {
		t.Fatal(err)
	}
	wait("passed on", func() bool { _, err := os.Stat(filepath.Join(desk, "message")); return err == nil })
	b, _ := os.ReadFile(filepath.Join(desk, "message"))
	write(in, "Another Claude session sent a message:\n<cross-session-message from=\"local_relay\" from-name=\"relay\">\n"+string(b)+"\n</cross-session-message>\n\nThis came from another Claude session.")
	wait("answered", func() bool { return target().State == "idle" })
	chat, err := c.Chat(t.Context(), "shalom-target-test")
	if err != nil || len(chat.Messages) < 2 {
		t.Fatalf("%v %+v", err, chat)
	}
	m := chat.Messages[len(chat.Messages)-2:]
	if m[0].Text != "Answer with only the word pomegranate." || !strings.Contains(strings.ToLower(m[1].Text), "pomegranate") {
		t.Fatalf("%+v", m)
	}
	// A question came up in it, which this computer's list doesn't show yet.
	is("needs_input")
	if err := c.Send(t.Context(), "shalom-target-test", "Never mind."); err != nil {
		t.Fatal(err)
	}
	wait("refused", func() bool { s := target(); return s.State == "failed" && strings.Contains(s.Note, "waiting") })
	if calls, _ := os.ReadFile(filepath.Join(desk, "calls")); strings.Contains(string(calls), "list_events") {
		t.Fatal("the mod read a conversation")
	}
}
