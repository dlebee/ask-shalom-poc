package codex

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/appserver"
	"github.com/dlebee/ask-shalom-poc/session"
)

// stand is an app-server that answers from a table and notes what it was asked.
type stand struct {
	mu    sync.Mutex
	says  map[string]string // by method: the result, or "!" and an error
	asked []string
	said  func(appserver.Event)
}

func (s *stand) note(what string, v any) {
	b, _ := json.Marshal(v)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, what+" "+string(b))
}

func (s *stand) has(part string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.asked, func(a string) bool { return strings.Contains(a, part) })
}

func (s *stand) Ask(_ context.Context, method string, params, out any) error {
	s.note(method, params)
	s.mu.Lock()
	says := s.says[method]
	s.mu.Unlock()
	if why, bad := strings.CutPrefix(says, "!"); bad {
		return errors.New(why)
	}
	if out == nil || says == "" {
		return nil
	}
	return json.Unmarshal([]byte(says), out)
}
func (s *stand) Reply(id json.RawMessage, v any) error { s.note("reply "+string(id), v); return nil }
func (s *stand) Refuse(id json.RawMessage, why string) error {
	s.note("refuse "+string(id), why)
	return nil
}

func (s *stand) tell(id, method, params string) {
	e := appserver.Event{Method: method, Params: json.RawMessage(params)}
	if id != "" {
		e.ID = json.RawMessage(id)
	}
	s.said(e)
}

func at(t *testing.T, threads string) (*client, *stand) {
	s := &stand{says: map[string]string{"thread/list": `{"data":[` + threads + `]}`}}
	c := newCodex()
	c.home, c.temp, c.pics = "/home/me", []string{"/tmp"}, filepath.Join(t.TempDir(), "pics")
	c.start = func(_ context.Context, said func(appserver.Event)) (server, error) { s.said = said; return s, nil }
	return &client{c}, s
}

func get(t *testing.T, c *client, name string) session.Session {
	t.Helper()
	r, err := c.c.find(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	return r.Session
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}

func TestList(t *testing.T) {
	c, _ := at(t, `
		{"id":"x-aaaa","name":"Docs","cwd":"/code/app","createdAt":10,"updatedAt":50,"recencyAt":null,"model":"gpt","reasoningEffort":"low","status":{"type":"notLoaded"}},
		{"id":"x-bbbb","name":"Docs","cwd":"/code/app","createdAt":20,"updatedAt":50,"forkedFromId":"x-aaaa","status":{"type":"idle"}},
		{"id":"x-cccc","name":null,"preview":"Fix a/b in the parser and then look at everything else that it could have broken","cwd":"/home/me","createdAt":30,"forkedFromId":"x-bbbb","status":{"type":"notLoaded"}},
		{"id":"x-dddd","name":"call","cwd":"/tmp/voice","createdAt":40,"status":{"type":"idle"}}`)
	ss, err := c.List(t.Context())
	if err != nil || len(ss) != 3 {
		t.Fatal(err, ss)
	}
	if a := ss[0]; a.Name != "Docs aaaa" || a.State != session.Asleep || a.Model != "gpt (low)" || a.Workspace != "app" || a.Owner != "" || a.Active.Unix() != 50 {
		t.Errorf("%+v", a)
	}
	if b := ss[1]; b.Name != "Docs bbbb" || b.State != string(v1.SessionIdle) || b.Owner != session.InShalom || b.Parent != "Docs aaaa" {
		t.Errorf("%+v", b)
	}
	if d := ss[2]; d.Name != "Fix a-b in the parser and then look at everything else that…" || d.Workspace != session.DefaultWorkspace || d.Parent != "Docs aaaa" || d.From != "Docs bbbb" {
		t.Errorf("%+v", d)
	}
}

const one = `{"id":"t1","name":"docs","cwd":"/code/app","createdAt":10,"status":{"type":"idle"}}`

func TestAsksTheOwner(t *testing.T) {
	c, s := at(t, one)
	if err := c.Send(t.Context(), "docs", "go"); err != nil {
		t.Fatal(err)
	}
	for _, a := range s.asked { // the owner's own settings decide what it may do
		for _, no := range []string{"approvalPolicy", "sandbox", "permissions", "approvalsReviewer"} {
			if strings.Contains(a, no) {
				t.Errorf("%s changes what it may do", a)
			}
		}
	}
	s.tell("", "turn/started", `{"threadId":"t1","turn":{"id":"u1"}}`)
	if x := get(t, c, "docs"); x.State != string(v1.SessionRunning) {
		t.Errorf("%+v", x)
	}
	s.tell("", "item/started", `{"threadId":"t1","item":{"type":"fileChange","id":"f1","changes":[{"path":"/code/app/a.go"}]}}`)
	s.tell("7", "item/commandExecution/requestApproval", `{"threadId":"t1","command":"rm -r x","reason":"to  clean","availableDecisions":["accept",{"acceptWithExecpolicyAmendment":{}},"cancel"]}`)
	s.tell(`"r8"`, "item/fileChange/requestApproval", `{"threadId":"t1","itemId":"f1","grantRoot":"/code"}`)
	s.tell("9", "item/permissions/requestApproval", `{"threadId":"t1","permissions":{"network":{"enabled":true},"fileSystem":null}}`)
	for _, w := range []struct {
		yes   bool
		ask   []string
		reply string
	}{
		{false, []string{"Run this command?", "“to clean”", "rm -r x"}, `reply 7 {"decision":"cancel"}`},
		{true, []string{"Change /code/app/a.go?", "anywhere in /code"}, `reply "r8" {"decision":"accept"}`},
		{true, []string{`"network"`}, `reply 9 {"permissions":{"network":{"enabled":true}},"scope":"turn"}`},
	} {
		x := get(t, c, "docs")
		for _, a := range w.ask {
			if x.State != string(v1.SessionNeedsYou) || !strings.Contains(x.Ask, a) {
				t.Errorf("want %q: %+v", a, x)
			}
		}
		if err := c.Answer(t.Context(), "docs", w.yes); err != nil || !s.has(w.reply) {
			t.Errorf("%v: no %s in %v", err, w.reply, s.asked)
		}
	}
	if err := c.Answer(t.Context(), "docs", true); err == nil {
		t.Error("answered what nobody asked")
	}
	s.tell("10", "something/new", `{"threadId":"t1"}`)
	eventually(t, "what isn't known waits forever", func() bool { return s.has("refuse 10") })
	// Gone while it asks: nobody can answer that any more.
	s.tell("11", "item/commandExecution/requestApproval", `{"threadId":"t1","command":"ls"}`)
	s.tell("", appserver.Gone, `{}`)
	if x := get(t, c, "docs"); x.State != string(v1.SessionFailed) || x.Ask != "" {
		t.Errorf("%+v", x)
	}
}

func TestLater(t *testing.T) {
	c, s := at(t, one)
	if err := c.Send(t.Context(), "docs", "go"); err != nil {
		t.Fatal(err)
	}
	s.tell("", "turn/started", `{"threadId":"t1","turn":{"id":"u1"}}`)
	for _, x := range []string{"first", "second", "third"} {
		if err := c.SendLater(t.Context(), "docs", x); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.SendNow(t.Context(), "docs", "second"); err != nil || !s.has(`"expectedTurnId":"u1"`) {
		t.Fatal(err, s.asked)
	}
	s.says["thread/turns/list"] = `{"data":[]}`
	if chat, err := c.Chat(t.Context(), "docs"); err != nil || len(chat.Sent) != 2 || !chat.Sent[0].Later {
		t.Errorf("%v %+v", err, chat)
	}
	s.tell("", "turn/completed", `{"threadId":"t1","turn":{"id":"u1","status":"completed"}}`)
	eventually(t, "they weren't sent", func() bool { return s.has(`first\n\nthird`) })
	if s.has("thread/unsubscribe") {
		t.Error("let go while there was more to do")
	}
	s.tell("", "turn/started", `{"threadId":"t1","turn":{"id":"u2"}}`)
	s.tell("", "turn/completed", `{"threadId":"t1","turn":{"id":"u2","status":"completed"}}`)
	eventually(t, "it isn't let go", func() bool { return s.has("thread/unsubscribe") })
	if x := get(t, c, "docs"); x.State != string(v1.SessionIdle) || x.Answered.IsZero() {
		t.Errorf("%+v", x)
	}
}

func TestElsewhere(t *testing.T) {
	c, s := at(t, strings.Replace(one, "idle", "notLoaded", 1))
	s.says["thread/resume"] = "!Codex: thread already has an active writer"
	err := c.Send(t.Context(), "docs", "go")
	if x := get(t, c, "docs"); err == nil || x.Owner != session.InCodex || x.State != session.Asleep || s.has("turn/start") {
		t.Errorf("%v %+v", err, x)
	}
	s.says["thread/resume"] = ""
	if err := c.Send(t.Context(), "docs", "go"); err != nil || get(t, c, "docs").Owner != session.InShalom {
		t.Error(err, "it is free again")
	}
}

func TestChat(t *testing.T) {
	c, s := at(t, one)
	s.says["thread/turns/list"] = `{"data":[
		{"id":"u2","status":"inProgress","startedAt":200,"items":[{"type":"userMessage","id":"m3","content":[{"type":"text","text":"more"},{"type":"localImage","path":"/x.png"}]}]},
		{"id":"u1","status":"completed","startedAt":100,"completedAt":105,"durationMs":5000,"items":[
			{"type":"userMessage","id":"m1","content":[{"type":"text","text":"hi"}]},{"type":"reasoning","id":"r","content":["secret"]},
			{"type":"commandExecution","id":"c1","command":"/bin/zsh -lc 'go test ./...'","status":"completed","aggregatedOutput":"ok\n"},{"type":"agentMessage","id":"m2","text":"done"}]}]}`
	if _, err := c.List(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.tell("", "turn/started", `{"threadId":"t1","turn":{"id":"u2"}}`)
	s.tell("", "item/started", `{"threadId":"t1","item":{"type":"commandExecution","id":"c2","command":"make","status":"inProgress"}}`)
	s.tell("", "item/agentMessage/delta", `{"threadId":"t1","itemId":"m4","delta":"wor"}`)
	s.tell("", "item/agentMessage/delta", `{"threadId":"t1","itemId":"m4","delta":"king"}`)
	chat, err := c.Chat(t.Context(), "docs")
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, m := range chat.Messages {
		got += m.Role + "=" + m.Text + "|"
	}
	if want := "you=hi|tool=Bash: go test ./...|agent=done|you=more\n(a picture)|tool=Bash: make|agent=working|"; got != want {
		t.Errorf("%q", got)
	}
	if chat.Messages[2].Took != 5000 || len(chat.Steps) != 1 || chat.Steps[0] != "Bash: make" {
		t.Errorf("%+v", chat)
	}
}

func TestAsks(t *testing.T) {
	c, s := at(t, one)
	s.says["thread/resume"] = `{"approvalPolicy":"on-request","approvalsReviewer":"user","sandbox":{"type":"workspaceWrite","writableRoots":["/more"],"networkAccess":true}}`
	is := func(want string) {
		t.Helper()
		if x := get(t, c, "docs"); x.Asks != want || len(x.CanAsk) != 2 {
			t.Errorf("asks %q, not %q", x.Asks, want)
		}
	}
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	turn := func(id string) {
		s.tell("", "turn/completed", `{"threadId":"t1","turn":{"id":"u0","status":"completed"}}`)
		s.mu.Lock()
		s.asked = nil
		s.mu.Unlock()
		ok(c.Send(t.Context(), "docs", "go"))
		s.tell("", "turn/started", `{"threadId":"t1","turn":{"id":"`+id+`"}}`)
	}
	is(session.AsksAsSet)
	ok(c.SetAsks(t.Context(), "docs", session.AsksNever))
	is(session.AsksNever)
	if s.has("settings/update") {
		t.Error("told Codex about a session that isn't open")
	}
	// Another start of the app before the message.
	c.c.mu.Lock()
	c.c.asksOf = nil
	c.c.mu.Unlock()
	turn("u1")
	if !s.has(`turn/start {"approvalPolicy":"on-request","approvalsReviewer":"auto_review"`) || !s.has(`"/more"`) {
		t.Error(s.asked)
	}
	is(session.AsksNever)
	// While it works: at once.
	ok(c.SetAsks(t.Context(), "docs", session.AsksAlways))
	if !s.has(`thread/settings/update {"approvalPolicy":"untrusted","approvalsReviewer":"user"`) || !s.has(`turn/settings/update {"approvalsReviewer":"user","threadId":"t1","turnId":"u1"}`) {
		t.Error(s.asked)
	}
	is(session.AsksAlways)
	// What is changed in the ChatGPT app holds.
	s.says["thread/resume"] = `{"approvalPolicy":"never","approvalsReviewer":"user","sandbox":{"type":"dangerFullAccess"}}`
	turn("u2")
	if s.has("approvalPolicy") {
		t.Error("changed what the owner picked there", s.asked)
	}
	is(session.AsksAsSet)
	s.tell("", "thread/settings/updated", `{"threadId":"t1","threadSettings":{"approvalPolicy":"on-request","approvalsReviewer":"auto_review","sandboxPolicy":{"type":"workspaceWrite"}}}`)
	is(session.AsksNever)
	// Not allowed.
	s.says["configRequirements/read"] = `{"requirements":{"allowedApprovalsReviewers":["user"]}}`
	if c.SetAsks(t.Context(), "docs", session.AsksNever) == nil || c.SetAsks(t.Context(), "docs", session.AsksCommands) == nil {
		t.Error("took what can't be")
	}
}

func TestStartedHereDoesNotAsk(t *testing.T) {
	for _, x := range []struct{ policy, rules, want string }{
		{"on-request", `{"requirements":null}`, session.AsksNever},
		{"on-request", `{"requirements":{"allowedApprovalsReviewers":["user"]}}`, session.AsksAsSet},
		{"never", `{"requirements":null}`, "dontAsk"},
	} {
		c, s := at(t, one)
		s.says["configRequirements/read"] = x.rules
		s.says["thread/start"] = `{"thread":` + one + `,"approvalPolicy":"` + x.policy + `","approvalsReviewer":"user","sandbox":{"type":"readOnly"}}`
		got, err := c.Start(t.Context(), session.StartRequest{Workspace: t.TempDir(), Prompt: "go"})
		if err != nil || got.Asks != x.want || s.has(`"auto_review"`) != (x.want == session.AsksNever) {
			t.Errorf("%+v: %v %q %v", x, err, got.Asks, s.asked)
		}
	}
}
