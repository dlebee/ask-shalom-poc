package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

// TestMain also stands in for `cursor-agent acp` when FAKE_ACP is set. It logs what it was asked.
func TestMain(m *testing.M) {
	mode := os.Getenv("FAKE_ACP")
	if mode == "" {
		os.Exit(m.Run())
	}
	log, _ := os.OpenFile(os.Getenv("FAKE_LOG"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	fmt.Fprintln(log, "START")
	s := bufio.NewScanner(os.Stdin)
	s.Buffer(nil, 1<<20)
	n := 0
	for s.Scan() {
		var q struct {
			ID     int
			Method string
			Params struct {
				SessionID string
				Prompt    []struct{ Text string }
			}
		}
		_ = json.Unmarshal(s.Bytes(), &q)
		result := "{}"
		switch q.Method {
		case "session/new":
			n++
			result = fmt.Sprintf(`{"sessionId":"s%d"}`, n)
		case "session/prompt":
			text := q.Params.Prompt[0].Text
			fmt.Fprintf(log, "%s %q\n", q.Params.SessionID, text)
			if strings.Contains(text, "die") {
				os.Exit(1)
			}
			if strings.Contains(text, "hang") {
				continue
			}
			answer := `{"reply":"done"}`
			if strings.HasSuffix(text, "USER: look\nYOU:") {
				answer = `{"tool":"peek","arguments":{}}`
			}
			for _, part := range []string{answer[:5], answer[5:]} {
				b, _ := json.Marshal(part)
				fmt.Printf(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"%s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":%s}}}}`+"\n", q.Params.SessionID, b)
			}
			result = `{"stopReason":"end_turn"}`
		}
		fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":%s}`+"\n", q.ID, result)
	}
	os.Exit(0)
}

func TestLive(t *testing.T) {
	h, g := hedgeAfter, giveUp
	hedgeAfter, giveUp = 700*time.Millisecond, 5*time.Second
	defer func() { hedgeAfter, giveUp = h, g }()
	d := t.TempDir()
	log, bin := filepath.Join(d, "log"), filepath.Join(d, "cli")
	self, _ := os.Executable()
	// kept open it is the fake above; asked once it answers "alone"
	body := fmt.Sprintf("#!/bin/sh\nfor a; do last=$a; done\nif [ \"$last\" = acp ]; then FAKE_ACP=1 FAKE_LOG='%s' exec '%s'; fi\necho '{\"result\":\"{\\\"reply\\\":\\\"alone\\\"}\"}'\n", log, self)
	if err := os.WriteFile(bin, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &Model{Kind: Cursor, Model: "composer-2.5-fast", Bin: bin, Workdir: d, live: &live{bin: bin, model: "composer-2.5-fast", dir: d}}
	defer m.live.close()
	chat := func(msgs ...shalom.Message) shalom.Message {
		t.Helper()
		a, err := m.Chat(context.Background(), msgs, nil)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	look := shalom.Message{Role: "user", Content: "look"}
	a := chat(look)
	if len(a.ToolCalls) != 1 {
		t.Fatalf("%+v", a)
	}
	a.Role = "assistant"
	if b := chat(look, a, shalom.Message{Role: "tool", Content: "seen"}); b.Content != "done" {
		t.Errorf("%+v", b)
	}
	if b := chat(shalom.Message{Role: "user", Content: "new turn"}); b.Content != "done" {
		t.Errorf("%+v", b)
	}
	for _, bad := range []string{"die", "hang"} {
		if b := chat(shalom.Message{Role: "user", Content: bad}); b.Content != "alone" {
			t.Errorf("%s: %+v", bad, b)
		}
		if b := chat(shalom.Message{Role: "user", Content: "after " + bad[:1]}); b.Content != "done" {
			t.Errorf("after %s: %+v", bad, b)
		}
	}
	b, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) < 4 || lines[2] != `s1 "TOOL RESULT: seen\nYOU:"` || !strings.HasPrefix(lines[3], "s2 ") {
		t.Errorf("a step after a tool sends only what is new, a new turn starts clean:\n%s", b)
	}
	if n := strings.Count(string(b), "START"); n != 3 {
		t.Errorf("started %d times", n)
	}
}

func TestCanLive(t *testing.T) {
	for id, want := range map[string]bool{"": true, "composer-2.5-fast": true, "composer-2.5": true, "grok-4.7-low-fast": false, "claude-opus-5-high": false} {
		if got := (&Model{Kind: Cursor, Model: id}).canLive(); got != want {
			t.Errorf("%s: %v", id, got)
		}
	}
	if (&Model{Kind: Claude, Model: "haiku"}).canLive() {
		t.Error("claude")
	}
}
