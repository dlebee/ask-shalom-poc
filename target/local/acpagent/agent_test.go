package acpagent

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/acp"
	"github.com/dlebee/ask-shalom-poc/session"
)

// The test's own program plays Cursor's or Grok's, with its conversations in a file.
func TestMain(m *testing.M) {
	if f := os.Getenv("ACPAGENT_FAKE"); f != "" {
		play(f, os.Getenv("ACPAGENT_HOW"))
		return
	}
	os.Exit(m.Run())
}

type saved struct {
	ID, Dir, Title string
	At             time.Time
	Said           [][2]string
}

func stored(f string) (l []*saved) {
	b, _ := os.ReadFile(f)
	_ = json.Unmarshal(b, &l)
	return
}

func store(f string, l []*saved) {
	b, _ := json.Marshal(l)
	_ = os.WriteFile(f, b, 0o600)
}

func play(f, how string) {
	var mu sync.Mutex
	say := func(form string, a ...any) { mu.Lock(); defer mu.Unlock(); fmt.Printf(form+"\n", a...) }
	quote := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	chunk := func(id, kind, text string) {
		say(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":%q,"update":{"sessionUpdate":%q,"content":{"type":"text","text":%s}}}}`, id, kind, quote(text))
	}
	models := func(v string) string {
		return `{"configOptions":[{"id":"model","currentValue":` + quote(v) + `,"options":[{"value":"a[effort=high]","name":"A"},{"value":"b[effort=low]","name":"B"}]}]}`
	}
	busy := map[string]string{} // conversation -> the turn's id
	auto := map[string]bool{}   // as with the real one: only closing it ends that
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var m struct {
			ID     json.RawMessage
			Method string
			Params struct {
				SessionID, Cwd, Value string
				Prompt                []struct{ Text string }
				Meta                  struct{ AutoMode bool } `json:"_meta"`
			}
			Result struct{ Outcome struct{ OptionID string } }
		}
		_ = json.Unmarshal(in.Bytes(), &m)
		p := m.Params
		answer := func(r string) { say(`{"jsonrpc":"2.0","id":%s,"result":%s}`, m.ID, r) }
		all := stored(f)
		one := &saved{}
		for _, s := range all {
			if s.ID == p.SessionID {
				one = s
			}
		}
		end := func(id, why string) {
			if t := busy[id]; t != "" {
				delete(busy, id)
				say(`{"jsonrpc":"2.0","id":%s,"result":{"stopReason":%q}}`, t, why)
			}
		}
		switch m.Method {
		case "initialize":
			auth := "cached_token"
			if how == "out" {
				if _, err := os.Stat(f + ".in"); err != nil {
					auth = "grok.com"
				}
			}
			answer(`{"protocolVersion":1,"agentCapabilities":{"loadSession":true,"sessionCapabilities":{"list":{},"close":{},"resume":{}}},"authMethods":[{"id":"` + auth + `"}]}`)
		case "session/list":
			var l []string
			for _, s := range all {
				l = append(l, fmt.Sprintf(`{"sessionId":%q,"cwd":%s,"title":%s,"updatedAt":%q}`, s.ID, quote(s.Dir), quote(s.Title), s.At.Format(time.RFC3339Nano)))
			}
			answer(`{"sessions":[` + strings.Join(l, ",") + `]}`)
		case "session/new":
			if strings.HasSuffix(p.Cwd, "untrusted") {
				say(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32600,"message":"Workspace Trust Required: x"}}`, m.ID)
				continue
			}
			id := fmt.Sprintf("new%d", len(all))
			store(f, append(all, &saved{ID: id, Dir: p.Cwd, At: time.Now()}))
			answer(strings.Replace(models("a[effort=high]"), "{", `{"sessionId":"`+id+`",`, 1))
		case "session/load":
			if one.Title == "Held" {
				say(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32600,"message":"Invalid request","data":{"code":"held_by_other_process"}}}`, m.ID)
				continue
			}
			for _, x := range one.Said {
				chunk(one.ID, x[0], x[1])
			}
			answer(models("a[effort=high]"))
		case "session/set_config_option":
			answer(models(p.Value))
		case "session/prompt":
			t := p.Prompt[0].Text
			one.Said, one.At = append(one.Said, [2]string{"user_message_chunk", t}), time.Now()
			busy[p.SessionID] = string(m.ID)
			switch t {
			case "long":
				chunk(one.ID, "agent_message_chunk", "working")
			case "tool":
				say(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":%q,"update":{"sessionUpdate":"tool_call","toolCallId":"t%d","title":"touch x","kind":"execute","status":"pending","rawInput":{"command":"touch x"}}}}`, one.ID, len(one.Said))
				if auto[one.ID] {
					chunk(one.ID, "agent_message_chunk", "did it")
					end(one.ID, "end_turn")
					break
				}
				say(`{"jsonrpc":"2.0","id":"q%s","method":"session/request_permission","params":{"sessionId":%q,"toolCall":{"toolCallId":"t","title":"touch x","kind":"execute","rawInput":{"command":"touch x"}},"options":[{"optionId":"always","kind":"allow_always"},{"optionId":"yes","kind":"allow_once"},{"optionId":"no","kind":"reject_once"}]}}`, one.ID, one.ID)
			case "die":
				os.Exit(1)
			default:
				one.Said = append(one.Said, [2]string{"agent_message_chunk", "re: " + t})
				chunk(one.ID, "agent_message_chunk", "re: ")
				chunk(one.ID, "agent_message_chunk", t)
				end(one.ID, "end_turn")
			}
			store(f, all)
		case "session/cancel":
			end(p.SessionID, "cancelled")
		case "session/resume":
			auto[p.SessionID] = auto[p.SessionID] || p.Meta.AutoMode
			answer(models("a[effort=high]"))
		case "session/close", "authenticate":
			delete(auto, p.SessionID)
			answer(`{}`)
		case "":
			if id, ok := strings.CutPrefix(strings.Trim(string(m.ID), `"`), "q"); ok {
				chunk(id, "agent_message_chunk", "you said "+m.Result.Outcome.OptionID)
				end(id, "end_turn")
			}
		}
	}
}

type clock struct {
	mu sync.Mutex
	d  time.Duration
}

func (c *clock) now() time.Time       { c.mu.Lock(); defer c.mu.Unlock(); return time.Now().Add(c.d) }
func (c *clock) pass(d time.Duration) { c.mu.Lock(); c.d += d; c.mu.Unlock() }

func set(t *testing.T, how string, l ...*saved) (*client, string, *clock) {
	t.Helper()
	home, _ := filepath.EvalSymlinks(t.TempDir())
	f := filepath.Join(t.TempDir(), "all.json")
	for _, s := range l {
		s.Dir = filepath.Join(home, s.Dir)
		_ = os.MkdirAll(s.Dir, 0o700)
	}
	store(f, l)
	p, c := newProgram(KindGrok, "Grok Build"), &clock{}
	p.home, p.dir, p.temp, p.now, p.trust = home, filepath.Join(home, ".shalom"), []string{filepath.Join(home, "temp")}, c.now, "say yes there"
	t.Setenv("ACPAGENT_FAKE", f)
	t.Setenv("ACPAGENT_HOW", how)
	p.command = func() ([]string, error) { return []string{os.Args[0]}, nil }
	t.Cleanup(func() {
		if p.conn != nil {
			p.conn.Stop()
		}
	})
	return &client{p}, f, c
}

// until waits for a session to be in a state, and gives it.
func until(t *testing.T, c *client, name, state string) session.Session {
	t.Helper()
	var last session.Session
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		l, err := c.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range l {
			if s.Name == name {
				if last = s; s.State == state {
					return s
				}
			}
		}
	}
	t.Fatalf("%s isn't %s but %+v", name, state, last)
	return last
}

func TestAsksOrNot(t *testing.T) {
	c, _, _ := set(t, "", &saved{ID: "aaaa1", Dir: "shop", Title: "Shop", At: time.Now()})
	c.p.auto = true
	s := until(t, c, "Shop", "asleep")
	if s.Asks != session.AsksNever || len(s.CanAsk) != 2 {
		t.Errorf("%+v", s)
	}
	last := func(want string) {
		t.Helper()
		until(t, c, "Shop", "idle")
		if s := said(t, c, "Shop"); !strings.HasSuffix(s, want) {
			t.Error(s)
		}
	}
	ok(t, c.Send(t.Context(), "Shop", "tool"))
	last("agent: did it")
	asks := func() {
		t.Helper()
		ok(t, c.Send(t.Context(), "Shop", "tool"))
		until(t, c, "Shop", "needs-you")
		ok(t, c.Answer(t.Context(), "Shop", true))
		last("agent: you said yes")
	}
	ok(t, c.SetAsks(t.Context(), "Shop", session.AsksAlways)) // while nothing is under way
	if s := until(t, c, "Shop", "idle"); s.Asks != session.AsksAlways {
		t.Error(s.Asks)
	}
	asks()
	ok(t, c.SetAsks(t.Context(), "Shop", session.AsksNever))
	ok(t, c.Send(t.Context(), "Shop", "tool"))
	last("agent: did it")
	ok(t, c.Send(t.Context(), "Shop", "long"))
	until(t, c, "Shop", "running")
	ok(t, c.SetAsks(t.Context(), "Shop", session.AsksAlways)) // while it works: after that turn
	ok(t, c.Stop(t.Context(), "Shop"))
	until(t, c, "Shop", "idle")
	asks()
	c.p.conn.Stop() // it is remembered
	<-c.p.conn.Gone()
	asks()
	n, err := c.Start(t.Context(), session.StartRequest{Name: "New", Workspace: "shop", Prompt: "tool"})
	ok(t, err)
	until(t, c, n.Name, "idle") // a new one doesn't ask
	if err := c.SetAsks(t.Context(), "Shop", session.AsksCommands); err == nil {
		t.Error("it has no such choice")
	}
	c.p.auto = false // Cursor
	if s := until(t, c, "Shop", "idle"); s.Asks != "" || c.SetAsks(t.Context(), "Shop", session.AsksNever) == nil {
		t.Errorf("%+v", s)
	}
}

func said(t *testing.T, c *client, name string) string {
	t.Helper()
	chat, err := c.Chat(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	var l []string
	for _, m := range chat.Messages {
		l = append(l, m.Role+": "+m.Text)
	}
	for _, s := range chat.Sent {
		l = append(l, "to send: "+s.Text)
	}
	return strings.Join(l, " | ")
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestListAndRead(t *testing.T) {
	now := time.Now()
	c, _, _ := set(t, "", &saved{ID: "aaaa1", Dir: "shop", Title: "Fix a/b", At: now, Said: [][2]string{{"user_message_chunk", "hi"}, {"agent_message_chunk", "hello"}}},
		&saved{ID: "bbbb1", Dir: "shop", Title: "Twice", At: now}, &saved{ID: "cccc1", Dir: "blog", Title: "Twice", At: now}, &saved{ID: "dddd1", Dir: "blog", At: now},
		&saved{ID: "e", Dir: "temp/x", Title: "Script", At: now}, &saved{ID: "f", Dir: "shop", Title: "Old", At: now.Add(-keepFor - time.Hour)}, &saved{ID: "g", Dir: "shop", Title: "Cursor's", At: now})
	c.p.not = func(id string) bool { return id == "g" }
	l, err := c.List(t.Context())
	ok(t, err)
	names := ""
	for _, s := range l {
		names += s.Name + "/" + s.Workspace + "/" + s.State + " "
	}
	if names != "Fix a-b/shop/asleep Twice bbbb/shop/asleep Twice cccc/blog/asleep session dddd/blog/asleep " {
		t.Error(names)
	}
	if s := said(t, c, "Fix a-b"); s != "you: hi | agent: hello" {
		t.Error(s)
	}
	if s := until(t, c, "Fix a-b", "idle"); s.Model != "A (high)" {
		t.Errorf("%+v", s)
	}
	c.p.near = func(context.Context) []session.Workspace {
		return []session.Workspace{{Name: "shop", Path: "/other/shop"}, {Name: "claude's", Path: "/c"}}
	}
	w, err := c.Workspaces(t.Context())
	if err != nil || len(w) != 3 || w[2].Name != "claude's" {
		t.Errorf("%+v %v", w, err)
	}
	to, err := c.Rename(t.Context(), "Twice bbbb", "Shop / front")
	if err != nil || to != "Shop - front" || !c.p.has("bbbb1") {
		t.Error(to, err)
	}
	if _, err := c.Folder(t.Context(), "Twice bbbb"); err != nil { // its name until just now
		t.Error(err)
	}
}

func TestTurns(t *testing.T) {
	c, _, _ := set(t, "", &saved{ID: "aaaa1", Dir: "shop", Title: "Shop", At: time.Now()})
	send := func(s string) { t.Helper(); ok(t, c.Send(t.Context(), "Shop", s)) }
	send("hi")
	if s := until(t, c, "Shop", "idle"); s.Answered.IsZero() {
		t.Error("it doesn't say it answered")
	}
	if s := said(t, c, "Shop"); s != "you: hi | agent: re: hi" {
		t.Error(s)
	}
	// While it works a message waits; one sent now ends what it does.
	send("long")
	until(t, c, "Shop", "running")
	for !strings.Contains(said(t, c, "Shop"), "working") {
		time.Sleep(time.Millisecond)
	}
	send("after")
	send("urgent")
	if s := said(t, c, "Shop"); !strings.HasSuffix(s, "to send: after | to send: urgent") {
		t.Error(s)
	}
	ok(t, c.SendNow(t.Context(), "Shop", "urgent"))
	until(t, c, "Shop", "idle")
	if s := said(t, c, "Shop"); !strings.HasSuffix(s, "you: long | agent: working | you: urgent | agent: re: urgent | you: after | agent: re: after") {
		t.Error(s)
	}
	// Stopped: what was to come after isn't sent.
	send("long")
	send("never")
	ok(t, c.Stop(t.Context(), "Shop")) // at once: it may not have the message yet
	until(t, c, "Shop", "idle")
	if s := said(t, c, "Shop"); !strings.HasSuffix(s, "note: Stopped.") || strings.Contains(s, "never") {
		t.Error(s)
	}
	if err := c.Stop(t.Context(), "Shop"); err == nil {
		t.Error("stopped twice")
	}
}

func TestApprovals(t *testing.T) {
	c, _, _ := set(t, "", &saved{ID: "aaaa1", Dir: "shop", Title: "Shop", At: time.Now()})
	for approve, want := range map[bool]string{true: "you said yes", false: "you said no"} { // never "always"
		ok(t, c.Send(t.Context(), "Shop", "tool"))
		if s := until(t, c, "Shop", "needs-you"); s.Ask != "Bash: touch x" {
			t.Error(s.Ask)
		}
		if err := c.Send(t.Context(), "Shop", "more"); err == nil {
			t.Error("sent past a question")
		}
		if chat, _ := c.Chat(t.Context(), "Shop"); len(chat.Steps) != 1 || chat.Steps[0] != "Bash: touch x" {
			t.Errorf("%+v", chat.Steps)
		}
		ok(t, c.Answer(t.Context(), "Shop", approve))
		until(t, c, "Shop", "idle")
		if s := said(t, c, "Shop"); !strings.HasSuffix(s, "tool: Bash: touch x | agent: "+want) {
			t.Error(s)
		}
	}
	if err := c.Answer(t.Context(), "Shop", true); err == nil {
		t.Error("answered nothing")
	}
}

func TestStart(t *testing.T) {
	c, _, _ := set(t, "", &saved{ID: "aaaa1", Dir: "shop", Title: "Shop", At: time.Now()})
	s, err := c.Start(t.Context(), session.StartRequest{Name: "Mine", Workspace: "shop", Prompt: "hi", Pick: &session.ModelPick{Model: "b[effort=low]"}})
	if err != nil || s.Name != "Mine" || s.Workspace != "shop" {
		t.Fatalf("%+v %v", s, err)
	}
	if s := until(t, c, "Mine", "idle"); s.Model != "B (low)" {
		t.Errorf("%+v", s)
	}
	if s := said(t, c, "Mine"); s != "you: hi | agent: re: hi" {
		t.Error(s)
	}
	for _, dir := range []string{"untrusted", "temp"} {
		ok(t, os.MkdirAll(filepath.Join(c.p.home, dir), 0o700))
	}
	for where, why := range map[string]string{"~/untrusted": "say yes there", "~/temp": "temporary", "~/none": "no folder", "none": "no folder"} {
		if _, err := c.Start(t.Context(), session.StartRequest{Name: "x", Workspace: where}); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", where, err)
		}
	}
	m, err := c.Models(t.Context())
	if err != nil || len(m) != 2 || m[0].Name != "A (high)" {
		t.Errorf("%+v %v", m, err)
	}
}

// Another program wrote in it: that is read before going on, or it would be lost.
func TestWrittenElsewhere(t *testing.T) {
	c, f, clk := set(t, "", &saved{ID: "aaaa1", Dir: "shop", Title: "Shop", At: time.Now()})
	ok(t, c.Send(t.Context(), "Shop", "hi"))
	until(t, c, "Shop", "idle")
	clk.pass(fresh)
	until(t, c, "Shop", "idle") // now it knows when that was saved
	all := stored(f)
	all[0].Said, all[0].At = append(all[0].Said, [2]string{"user_message_chunk", "from elsewhere"}), time.Now().Add(time.Second)
	store(f, all)
	clk.pass(fresh)
	until(t, c, "Shop", session.Asleep)
	if s := said(t, c, "Shop"); s != "you: hi | agent: re: hi | you: from elsewhere" {
		t.Error(s)
	}
}

func TestLetGoAndGone(t *testing.T) {
	c, _, clk := set(t, "", &saved{ID: "aaaa1", Dir: "shop", Title: "Shop", At: time.Now()}, &saved{ID: "bbbb1", Dir: "shop", Title: "Held", At: time.Now()})
	if _, err := c.Chat(t.Context(), "Held"); err == nil || !strings.Contains(err.Error(), "another Grok Build window") {
		t.Error(err)
	}
	ok(t, c.Send(t.Context(), "Shop", "hi"))
	until(t, c, "Shop", "idle")
	clk.pass(letGo + time.Minute)
	until(t, c, "Shop", session.Asleep)
	ok(t, c.Send(t.Context(), "Shop", "die")) // the program ends in the middle
	until(t, c, "Shop", session.Asleep)
	if s := said(t, c, "Shop"); s != "you: hi | agent: re: hi" { // a new one goes on
		t.Error(s)
	}
}

func TestSignedOut(t *testing.T) {
	c, f, clk := set(t, "out", &saved{ID: "aaaa1", Dir: "shop", Title: "Shop", At: time.Now()})
	for range 2 {
		if _, err := c.List(t.Context()); err == nil || !strings.Contains(err.Error(), "Grok Build isn't signed in") {
			t.Error(err)
		}
	}
	ok(t, os.WriteFile(f+".in", nil, 0o600)) // the owner signs in
	clk.pass(again)
	until(t, c, "Shop", session.Asleep)
}

func TestWords(t *testing.T) {
	for want, x := range map[string]acp.Tool{
		"Bash: go test ./...":    {Kind: "execute", Title: "`x`", Input: json.RawMessage(`{"command":"go test\n ./..."}`)},
		"Read: /a/b.go":          {Kind: "read", Title: "Read File", Input: json.RawMessage(`{"path":"/a/b.go"}`)},
		"Edit: Edit File":        {Kind: "edit", Title: "Edit File"},
		"WebFetch: https://x.io": {Kind: "fetch", Input: json.RawMessage(`{"url":"https://x.io"}`)},
		"Some tool":              {Kind: "other", Title: "Some tool"},
	} {
		if got := toolLine(x); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
