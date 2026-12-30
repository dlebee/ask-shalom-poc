package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// The test's own program plays the agent.
func TestMain(m *testing.M) {
	if how := os.Getenv("ACP_FAKE"); how != "" {
		fake(how)
		return
	}
	os.Exit(m.Run())
}

func fake(how string) {
	var mu sync.Mutex
	say := func(f string, a ...any) { mu.Lock(); defer mu.Unlock(); fmt.Printf(f+"\n", a...) }
	update := func(s, u string) {
		say(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":%q,"update":%s}}`, s, u)
	}
	const settings = `[{"id":"model","name":"Model","category":"model","currentValue":"a","options":[{"value":"a","name":"A"},{"name":"More","options":[{"value":"b","name":"B"}]}]}]`
	busy := map[string]string{} // the turn under way
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 1<<20)
	for in.Scan() {
		var m struct {
			ID     json.RawMessage
			Method string
			Params struct {
				SessionID, Cwd, Cursor, Value, MethodID string
				Prompt                                  []struct{ Type, Text, Data string }
			}
			Result struct {
				Outcome struct{ Outcome, OptionID string }
			}
		}
		_ = json.Unmarshal(in.Bytes(), &m)
		p := m.Params
		answer := func(r string) { say(`{"jsonrpc":"2.0","id":%s,"result":%s}`, m.ID, r) }
		end := func(s, why string) {
			if id := busy[s]; id != "" {
				say(`{"jsonrpc":"2.0","id":%s,"result":{"stopReason":%q}}`, id, why)
				delete(busy, s)
			}
		}
		switch m.Method {
		case "initialize":
			fmt.Println("Welcome! This line is no message.")
			if how == "cursor" {
				answer(`{"protocolVersion":1,"agentCapabilities":{"loadSession":true,"sessionCapabilities":{"list":{}}},"authMethods":[{"id":"cursor_login"}]}`)
			} else {
				answer(`{"protocolVersion":1,"agentCapabilities":{"loadSession":true,"promptCapabilities":{"image":true},"sessionCapabilities":{"list":{},"resume":{},"close":{}}},"authMethods":[{"id":"` + map[bool]string{true: "grok.com", false: "cached_token"}[how == "out"] + `"}]}`)
			}
		case "authenticate":
			if p.MethodID != "cached_token" {
				os.Exit(3)
			}
			answer(`{}`)
		case "session/list":
			if p.Cursor == "" {
				answer(`{"sessions":[{"sessionId":"s1","cwd":"/a","title":"One","updatedAt":"2026-12-30T21:10:34.471Z"}],"nextCursor":"n"}`)
			} else {
				answer(`{"sessions":[{"sessionId":"s2","cwd":"/b","updatedAt":"?"}],"nextCursor":null}`)
			}
		case "session/new":
			switch {
			case how == "out":
				say(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32000,"message":"Authentication required","data":"no auth method id provided"}}`, m.ID)
			case p.Cwd == "/untrusted":
				say(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32600,"message":"Invalid request: Workspace Trust Required: /untrusted is not trusted."}}`, m.ID)
			case p.Cwd == "/die":
				fmt.Fprintln(os.Stderr, "first\nout of luck")
				os.Exit(1)
			default:
				answer(`{"sessionId":"new","configOptions":` + settings + `}`)
			}
		case "session/load":
			update(p.SessionID, `{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"hi"}}`)
			update(p.SessionID, `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"hello"}}`)
			answer(`{"configOptions":` + settings + `}`)
		case "session/close", "session/resume":
			answer(`{}`)
		case "session/set_config_option":
			answer(`{"configOptions":` + strings.Replace(settings, `"currentValue":"a"`, `"currentValue":"`+p.Value+`"`, 1) + `}`)
		case "session/prompt":
			end(p.SessionID, "cancelled")
			busy[p.SessionID] = string(m.ID)
			switch t := p.Prompt[0].Text; t {
			case "long":
				update(p.SessionID, `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"1"}}`)
			case "deaf":
				delete(busy, p.SessionID)
			case "tool":
				update(p.SessionID, `{"sessionUpdate":"tool_call","toolCallId":"t\n1","title":"touch x","kind":"execute","status":"pending","rawInput":{"command":"touch x"}}`)
				say(`{"jsonrpc":"2.0","id":"q","method":"session/request_permission","params":{"sessionId":%q,"toolCall":{"toolCallId":"t\n1","title":"touch x","content":[{"type":"content","content":{"type":"text","text":"Not in allowlist"}}]},"options":[{"optionId":"yes","name":"Allow once","kind":"allow_once"},{"optionId":"no","name":"Reject","kind":"reject_once"}]}}`, p.SessionID)
			case "plan":
				say(`{"jsonrpc":"2.0","id":7,"method":"cursor/update_todos","params":{"todos":[{"id":"a","content":"Step","status":"pending"}],"merge":true}}`)
				say(`{"jsonrpc":"2.0","id":8,"method":"cursor/something_new","params":{}}`)
				update(p.SessionID, `{"sessionUpdate":"something_new"}`)
				end(p.SessionID, "end_turn")
			default:
				update(p.SessionID, fmt.Sprintf(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"%d parts"}}`, len(p.Prompt)))
				end(p.SessionID, "end_turn")
			}
		case "session/cancel":
			end(p.SessionID, "cancelled")
		case "":
			if string(m.ID) == `"q"` {
				update("new", fmt.Sprintf(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":%q}}`, m.Result.Outcome.Outcome+" "+m.Result.Outcome.OptionID))
				end("new", "end_turn")
			}
		}
	}
	if how == "cursor" {
		time.Sleep(time.Minute) // it doesn't end with its input
	}
}

type told struct {
	mu  sync.Mutex
	all []Update
}

func (t *told) add(u Update) { t.mu.Lock(); t.all = append(t.all, u); t.mu.Unlock() }

func (t *told) text(k Kind) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := ""
	for _, u := range t.all {
		if u.Kind == k {
			s += u.Text
		}
	}
	return s
}

func start(t *testing.T, how string, ask func(context.Context, Ask) string) (*Conn, *told, context.Context) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	var u told
	c, err := Start(ctx, Options{Command: []string{os.Args[0]}, Env: append(os.Environ(), "ACP_FAKE="+how), Update: u.add, Ask: ask})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Stop)
	return c, &u, ctx
}

func TestConversations(t *testing.T) {
	c, u, ctx := start(t, "grok", nil)
	if c.Can != (Can{true, true, true, true, true}) {
		t.Errorf("can %+v", c.Can)
	}
	l, err := c.List(ctx, "")
	if err != nil || len(l) != 2 || l[0].Title != "One" || l[0].Dir != "/a" || l[0].Updated.Year() != 2026 || l[1].ID != "s2" || !l[1].Updated.IsZero() {
		t.Errorf("list %+v %v", l, err)
	}
	s, err := c.Load(ctx, "s1", "/a")
	if err != nil || len(u.all) != 2 || !u.all[0].Past || u.all[0].Kind != User || u.text(Said) != "hello" {
		t.Errorf("load %+v %v", u.all, err)
	}
	if m := s.Get("model"); m == nil || m.Value != "a" || len(m.Choices) != 2 || m.Choices[1] != (Choice{"b", "B"}) {
		t.Errorf("settings %+v", s)
	}
	if s, err = c.Set(ctx, "s1", "model", "b"); err != nil || s.Get("model").Value != "b" {
		t.Errorf("set %+v %v", s, err)
	}
	why, err := c.Prompt(ctx, "s1", "look", Picture{"image/png", []byte("x")})
	if err != nil || why != Done || u.text(Said) != "hello2 parts" || u.all[2].Past {
		t.Errorf("prompt %s %v %+v", why, err, u.all)
	}
	if err := c.Close(ctx, "s1"); err != nil {
		t.Error(err)
	}
}

func TestWhatOneLacks(t *testing.T) {
	c, _, ctx := start(t, "cursor", nil)
	_, e1 := c.Resume(ctx, "s1", "/a")
	_, e2 := c.Prompt(ctx, "s1", "look", Picture{"image/png", []byte("x")})
	for _, err := range []error{e1, c.Close(ctx, "s1"), e2} {
		if !errors.Is(err, ErrCannot) {
			t.Error(err)
		}
	}
	at := time.Now()
	c.Stop()
	if time.Since(at) > 5*time.Second {
		t.Error("it wasn't ended")
	}
	if _, err := c.List(ctx, ""); !errors.Is(err, ErrGone) {
		t.Error(err)
	}
}

func TestTroubles(t *testing.T) {
	c, _, ctx := start(t, "out", nil)
	if _, _, err := c.New(ctx, "/a"); !errors.Is(err, ErrSignIn) || errors.Is(err, ErrTrust) {
		t.Error(err)
	}
	c, _, ctx = start(t, "cursor", nil)
	if _, _, err := c.New(ctx, "/untrusted"); !errors.Is(err, ErrTrust) {
		t.Error(err)
	}
	if _, _, err := c.New(ctx, "/die"); !errors.Is(err, ErrGone) || !strings.Contains(err.Error(), "out of luck") {
		t.Error(err)
	}
}

func TestAsk(t *testing.T) {
	for _, x := range []struct{ choose, want string }{{"yes", "selected yes"}, {"no", "selected no"}, {"", "cancelled "}, {"made up", "cancelled "}} {
		var asked Ask
		c, u, ctx := start(t, "cursor", func(_ context.Context, a Ask) string { asked = a; return x.choose })
		id, _, _ := c.New(ctx, "/a")
		why, err := c.Prompt(ctx, id, "tool")
		if err != nil || why != Done || u.text(Said) != x.want || asked.Tool.Title != "touch x" || asked.Tool.Text != "Not in allowlist" || len(asked.Options) != 2 || asked.Session != id {
			t.Errorf("%q: %s %v %q %+v", x.choose, why, err, u.text(Said), asked)
		}
		if tool := u.all[0].Tool; tool.ID != "t\n1" || string(tool.Input) != `{"command":"touch x"}` {
			t.Errorf("%+v", tool)
		}
	}
	c, u, ctx := start(t, "cursor", nil) // nobody to ask
	id, _, _ := c.New(ctx, "/a")
	if _, err := c.Prompt(ctx, id, "tool"); err != nil || u.text(Said) != "cancelled " {
		t.Errorf("%v %q", err, u.text(Said))
	}
}

// Stopped while it waits for the owner: the question ends, and a yes given then doesn't count.
func TestCancelWhileAsking(t *testing.T) {
	asked, closed := make(chan bool), make(chan bool)
	c, u, ctx := start(t, "cursor", func(ctx context.Context, _ Ask) string { asked <- true; <-ctx.Done(); close(closed); return "yes" })
	id, _, _ := c.New(ctx, "/a")
	go func() { <-asked; c.Cancel(id) }()
	if why, err := c.Prompt(ctx, id, "tool"); err != nil || why != Cancelled {
		t.Error(why, err)
	}
	<-closed
	if _, err := c.Prompt(ctx, id, "hi"); err != nil {
		t.Error(err)
	}
	if s := u.text(Said); strings.Contains(s, "selected") {
		t.Error(s)
	}
}

func TestStopAndInterrupt(t *testing.T) {
	c, u, ctx := start(t, "cursor", nil)
	c.patience = 500 * time.Millisecond
	id, _, _ := c.New(ctx, "/a")
	short, cancel := context.WithCancel(ctx)
	time.AfterFunc(100*time.Millisecond, cancel)
	if why, err := c.Prompt(short, id, "long"); why != Cancelled || !errors.Is(err, context.Canceled) {
		t.Error(why, err)
	}
	first := make(chan string)
	go func() { why, _ := c.Prompt(ctx, id, "long"); first <- why }()
	for u.text(Said) != "11" {
		time.Sleep(5 * time.Millisecond)
	}
	why, err := c.Prompt(ctx, id, "hi")
	if a := <-first; a != Cancelled || why != Done || err != nil {
		t.Error(a, why, err)
	}
	short, cancel = context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if why, err := c.Prompt(short, id, "deaf"); why != Cancelled || err == nil {
		t.Error(why, err)
	}
}

func TestPlan(t *testing.T) {
	c, u, ctx := start(t, "cursor", nil)
	id, _, _ := c.New(ctx, "/a")
	if why, err := c.Prompt(ctx, id, "plan"); err != nil || why != Done {
		t.Fatal(why, err)
	}
	if len(u.all) != 1 || u.all[0].Kind != Plan || !u.all[0].Merge || u.all[0].Session != id || u.all[0].Steps[0] != (Step{"a", "Step", "pending"}) {
		t.Errorf("%+v", u.all)
	}
}
