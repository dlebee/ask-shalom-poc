package claude

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// hosted is a Claude session of the test's own, run as Claude Desktop runs one, answering its questions with pick, and yes to a hand-over.
type hosted struct {
	cmd     *exec.Cmd
	in      io.WriteCloser
	results chan map[string]any
	asked   []string
}

func hostSession(t *testing.T, dir, plugin, pick string, more ...string) *hosted {
	t.Helper()
	h := &hosted{results: make(chan map[string]any, 9)}
	h.cmd = exec.Command("claude", append([]string{"-p", "--model", "haiku", "--strict-mcp-config", "--plugin-dir", plugin, "--permission-prompt-tool", "stdio",
		"--input-format", "stream-json", "--output-format", "stream-json", "--verbose"}, more...)...)
	h.cmd.Dir = dir
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "CLAUDE") && !strings.HasPrefix(e, "ASK_SHALOM_INSIDE") {
			h.cmd.Env = append(h.cmd.Env, e)
		}
	}
	h.in, _ = h.cmd.StdinPipe()
	out, _ := h.cmd.StdoutPipe()
	if err := h.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.cmd.Process.Kill() })
	go func() {
		defer close(h.results)
		for r := bufio.NewReader(out); ; {
			l, err := r.ReadBytes('\n')
			var e map[string]any
			if json.Unmarshal(l, &e) == nil {
				switch e["type"] {
				case "result":
					h.results <- e
				case "control_request":
					input := e["request"].(map[string]any)["input"].(map[string]any)
					q := input["questions"].([]any)[0].(map[string]any)["question"].(string)
					h.asked = append(h.asked, q)
					said := pick
					if strings.HasPrefix(q, "Hand this") {
						said = "Hand it over"
					}
					input["answers"] = map[string]any{q: said}
					h.say(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": e["request_id"],
						"response": map[string]any{"behavior": "allow", "updatedInput": input}}})
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return h
}

func (h *hosted) say(v any) { b, _ := json.Marshal(v); _, _ = fmt.Fprintf(h.in, "%s\n", b) }

func (h *hosted) typed(s string) map[string]any {
	h.say(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": s}})
	select {
	case r := <-h.results:
		return r
	case <-time.After(25 * time.Second):
		return nil
	}
}

// ended says that it ended by itself, without an error.
func (h *hosted) ended() error {
	done := make(chan error, 1)
	go func() { done <- h.cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		return fmt.Errorf("still there")
	}
}

// TestHandoverForReal takes a session over, goes on with it, and gives it back, with the user's yes in between.
func TestHandoverForReal(t *testing.T) {
	if os.Getenv("LOCAL_HANDOVER") == "" {
		t.Skip("LOCAL_HANDOVER=1 starts a throwaway Claude session (haiku)")
	}
	dir := here.Real(t.TempDir())
	t.Setenv("ASK_SHALOM_DIR", filepath.Join(dir, "shalom"))
	plugin, _ := filepath.Abs("link")
	h := hostSession(t, dir, plugin, "Hand it over")
	id, _ := h.typed("Fact 1: my cat is Pixel. Reply only: ok")["session_id"].(string)
	cl := newClaude()
	cl.temp, cl.desktop = nil, filepath.Join(dir, "desktop")
	cl.show = func(string) error { return nil }
	if f := transcript(cl.home, id); id != "" && f != "" {
		t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(f)) }) // that folder's only
	}
	_ = os.MkdirAll(filepath.Join(cl.desktop, "o", "u"), 0o755)
	if err := os.WriteFile(filepath.Join(cl.desktop, "o", "u", "local_me.json"), fmt.Appendf(nil, `{"sessionId":"local_me","cliSessionId":%q,"title":"Me","cwd":%q,"model":"haiku"}`, id, dir), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &client{c: cl}
	me := func() session.Session {
		t.Helper()
		rows, err := cl.list(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.id == id {
				return r.Session
			}
		}
		t.Fatal("not listed")
		return session.Session{}
	}
	if err := c.TakeOver(t.Context(), me().Name); err != nil {
		t.Fatal(err)
	}
	if err := h.ended(); err != nil || len(h.asked) != 1 {
		t.Fatalf("Claude's own: %v, asked %q", err, h.asked)
	}
	cl.at = time.Time{}
	if s := me(); s.Handover != session.HandedOver || s.State != "idle" {
		t.Fatalf("%+v", s)
	}
	send := func(text string) {
		t.Helper()
		if err := c.Send(t.Context(), me().Name, text); err != nil {
			t.Fatal(err)
		}
	}
	done := func() {
		t.Helper()
		for end := time.Now().Add(25 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			cl.at = time.Time{}
			if s := me(); s.State == "idle" {
				return
			}
		}
		t.Fatalf("%+v", me())
	}
	ends := func(h *hosted, asked int) {
		t.Helper()
		if err := h.ended(); err != nil || len(h.asked) != asked {
			t.Fatalf("Claude's own: %v, asked %q", err, h.asked)
		}
	}
	// Claude has it open meanwhile: that one ends by itself, once it is behind.
	h = hostSession(t, dir, plugin, "", "--resume", id)
	time.Sleep(2 * time.Second)
	send("Fact 2: my dog is Waffle. Reply only: ok")
	ends(h, 0)
	done()
	// The user writes there, and leaves it here after all.
	h = hostSession(t, dir, plugin, "Leave it there", "--resume", id)
	h.typed("Fact 3: my fish is Bubble. Reply only: ok")
	ends(h, 1)
	send("Fact 4: my bird is Kiwi. Which facts have I told you? List only the facts.")
	done()
	chat, err := c.Chat(t.Context(), me().Name)
	if err != nil {
		t.Fatal(err)
	}
	knows := func(who, said string) {
		t.Helper()
		t.Logf("%s knows: %q", who, said)
		if !strings.Contains(said, "Pixel") || !strings.Contains(said, "Waffle") || !strings.Contains(said, "Kiwi") || strings.Contains(said, "Bubble") {
			t.Fail()
		}
	}
	knows("Ask Shalom", chat.Messages[len(chat.Messages)-1].Text)
	// The user takes it back there: the words go through.
	h = hostSession(t, dir, plugin, "Take it back", "--resume", id)
	said, _ := h.typed("Which facts have I told you? List only the facts.")["result"].(string)
	knows("Claude", said)
	cl.at = time.Time{}
	if s := me(); s.Handover != session.CanHandOver {
		t.Fatalf("%+v", s)
	}
	// Once more, and given back here while Claude has it open.
	if err := c.TakeOver(t.Context(), me().Name); err != nil {
		t.Fatal(err)
	}
	ends(h, 2)
	h = hostSession(t, dir, plugin, "", "--resume", id)
	time.Sleep(2 * time.Second)
	cl.at = time.Time{}
	if err := c.GiveBack(t.Context(), me().Name); err != nil {
		t.Fatal(err)
	}
	ends(h, 0)
}
