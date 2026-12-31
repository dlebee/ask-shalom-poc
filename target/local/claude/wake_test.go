package claude

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/pictures"
	"github.com/dlebee/ask-shalom-poc/session"
)

func TestWake(t *testing.T) {
	c, list, home := machine(t)
	dir := filepath.Join(c.c.desktop, "org", "user")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"sessionId": "local_1", "cliSessionId": "abcd-1", "title": "Docs", "cwd": home, "model": "claude-x", "effort": "low",
		"permissionMode": "auto", "sessionPermissionUpdates": []any{map[string]any{"type": "addDirectories", "directories": []string{"/other"}}, map[string]any{"type": "addRules", "rules": []any{}}}})
	if err := os.WriteFile(filepath.Join(dir, "local_1.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	var jobs []job
	ends, stopped := make(chan error), 0
	var more []any
	takes := true
	c.c.start = func(j job) (run, error) {
		jobs = append(jobs, j)
		return run{pid: 7, more: func(s string, _ []pictures.Picture, later bool) bool {
			if takes {
				more = append(more, s, later)
			}
			return takes
		}, wait: func() error { return <-ends }, stop: func() { stopped++; go func() { ends <- errors.New("terminated") }() }}, nil
	}
	is := func(state, note string) {
		t.Helper()
		var s session.Session
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			ss, err := c.List(t.Context())
			if err != nil || len(ss) != 1 || ss[0].Name != "Docs" {
				t.Fatalf("%v %+v", err, ss)
			}
			if s = ss[0]; s.State == state && strings.Contains(s.Note, note) && (note != "" || s.Note == "") {
				return
			}
		}
		t.Fatalf("%q %q, want %q %q", s.State, s.Note, state, note)
	}
	is("asleep", "")
	if err := c.Send(t.Context(), "Docs", " go on "); err != nil {
		t.Fatal(err)
	}
	if j := jobs[0]; len(jobs) != 1 || j.id != "abcd-1" || j.dir != home || j.model != "claude-x" || j.effort != "low" || j.text != "go on" || j.mode != "auto" || !slices.Equal(j.folders, []string{"/other"}) {
		t.Fatalf("%+v", jobs)
	}
	is("running", "")
	*list = []listed{{home, "home-4f", "abcd-1", 1, "busy", 7}} // claude lists it too, under a name of its own
	is("running", "")
	if err := errors.Join(c.Send(t.Context(), "Docs", "and more"), c.SendLater(t.Context(), "Docs", "then this")); err != nil || fmt.Sprint(more) != "[and more false then this true]" || len(jobs) != 1 {
		t.Fatal(err, more)
	}
	defer func(d time.Duration) { ending = d }(ending)
	ending, takes = 60*time.Millisecond, false // it is ending, and then it does or doesn't
	if err := c.Send(t.Context(), "Docs", "too late"); err == nil || !strings.Contains(err.Error(), "still working") {
		t.Fatal(err)
	}
	*list = nil
	if err := c.Answer(t.Context(), "Docs", true); err == nil || !strings.Contains(err.Error(), "isn't asking") {
		t.Fatal(err)
	}
	var got []string
	one := func(name string, choice bool) ask {
		return ask{id: name, text: name + "?", choice: choice, reply: func(yes bool, words string) error {
			got = append(got, fmt.Sprint(name, yes, words))
			return nil
		}}
	}
	jobs[0].asks([]ask{one("a", false), one("b", true), one("c", false)})
	is("needs-you", "")
	if ss, _ := c.List(t.Context()); ss[0].Ask != "a?" || ss[0].AskThere {
		t.Fatalf("%+v", ss)
	}
	if err := c.Answer(t.Context(), "Docs", true); err != nil {
		t.Fatal(err)
	}
	if err := c.Answer(t.Context(), "Docs", true); err == nil || !strings.Contains(err.Error(), "in words") {
		t.Fatal(err)
	}
	if err := errors.Join(c.Send(t.Context(), "Docs", "blue"), c.Answer(t.Context(), "Docs", false)); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got) != "[atrue bfalseblue cfalse]" {
		t.Fatal(got)
	}
	is("running", "")
	ends <- nil
	is("idle", "")
	if err := c.Send(t.Context(), "Docs", "again"); err != nil {
		t.Fatal(err)
	}
	is("running", "")
	ends <- errors.New("Not logged in")
	is("failed", "Not logged in")
	*list = []listed{{home, "Docs", "abcd-1", 1, "idle", 8}} // the owner opens it in Claude
	is("idle", CantReceive)
	if err := c.Send(t.Context(), "Docs", "hi"); err == nil || !strings.Contains(err.Error(), "is open in Claude") || len(jobs) != 2 {
		t.Fatalf("%v %d", err, len(jobs))
	}
	*list = nil
	is("asleep", "")

	// Opened in Claude while ours is at work: one row, theirs, and ours ends rather than ask.
	if err := c.Send(t.Context(), "Docs", "more"); err != nil {
		t.Fatal(err)
	}
	*list = []listed{{home, "Docs", "abcd-1", 5, "idle", 9}, {home, "Docs", "abcd-1", 4, "busy", 7}}
	is("idle", CantReceive)
	if stopped != 0 {
		t.Fatal("stopped at work")
	}
	jobs[2].asks([]ask{one("d", false)})
	*list = (*list)[:1]
	is("idle", CantReceive)
	if stopped != 1 || len(got) != 3 {
		t.Fatal(stopped, got)
	}
	*list = nil
	is("asleep", "")
}

type wire struct{ bytes.Buffer }

func (*wire) Close() error { return nil }

func TestHost(t *testing.T) {
	const req = `{"type":"control_request","request_id":"%s","request":{"subtype":"can_use_tool","tool_name":"%s","input":%s}}`
	var in wire
	var open []ask
	h := &host{in: &in, asks: func(a []ask) { open = a }}
	hear := func(id, tool, input string) { h.hear([]byte(fmt.Sprintf(req, id, tool, input))) }
	said := func(want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(in.String(), w) {
				t.Errorf("%s: no %s", in.String(), w)
			}
		}
		in.Reset()
	}
	hear("1", "Bash", `{"command":"touch x","timeout":5}`)
	hear("2", "AskUserQuestion", `{"questions":[{"question":"Which?","options":[{"label":"Red"},{"label":"Blue"}]}]}`)
	hear("3", "Write", `{"file_path":"/x"}`)
	hear("4", "mcp__a__b", `{"to":"you"}`)
	var texts []string
	for _, a := range open {
		texts = append(texts, a.text)
	}
	if got := strings.Join(texts, "|"); got != "Run this command?\n\n```sh\ntouch x\n```|Which? (Red / Blue) Write your answer to it.|Write /x?|Use mcp__a__b?\n\n```json\n{\n  \"to\": \"you\"\n}\n```" {
		t.Fatal(got)
	}
	all := open
	_ = all[0].reply(true, "")
	said(`"request_id":"1"`, `"behavior":"allow"`, `"command":"touch x"`, `"timeout":5`)
	_ = all[1].reply(false, "blue")
	said(`"allow"`, `"answers":{"Which?":"blue"}`)
	_ = all[2].reply(false, "")
	said(`"deny"`, "not yet")
	if len(open) != 1 {
		t.Fatal(open)
	}
	h.hear([]byte(`{"type":"control_cancel_request","request_id":"4"}`))
	if len(open) != 0 {
		t.Fatal(open)
	}
	h.hear([]byte(`{"type":"control_request","request_id":"5","request":{"subtype":"other"}}`))
	said(`"subtype":"error"`)
	for _, c := range []struct {
		line, want string
		err        error
	}{
		{`{"type":"result","result":"ok"}`, "", nil},
		{`{"type":"result","is_error":true,"result":"Not logged in\nmore"}`, "Not logged in", errors.New("exit 1")},
		{"No conversation found", "No conversation found", errors.New("exit 1")},
		{"", "exit 1", errors.New("exit 1")},
	} {
		h := &host{in: &in, asks: func([]ask) {}}
		h.hear([]byte(c.line))
		if err := h.outcome(c.err); (err == nil) != (c.want == "") || err != nil && err.Error() != c.want {
			t.Errorf("%s: %v", c.line, err)
		}
	}
}

func TestAsksAsMuchAsClaude(t *testing.T) {
	for mode, want := range map[string]string{"auto": "auto", "acceptEdits": "acceptEdits", "plan": "plan", "default": "manual", "bypassPermissions": "auto", "": "", "new-one": ""} {
		args := job{id: "x", mode: mode, folders: []string{"/other"}}.args()
		got := ""
		if i := slices.Index(args, "--permission-mode"); i >= 0 {
			got = args[i+1]
		}
		if got != want || !slices.Contains(args, "--add-dir=/other") || !slices.Contains(args, inApp) {
			t.Errorf("%q: %q", mode, args)
		}
	}
}

// It goes on until it has come to every message, and takes none once it is ending.
func TestMore(t *testing.T) {
	var in wire
	h := &host{in: &in, asks: func([]ask) {}}
	if !h.more("one", nil, false) || !h.more("two", nil, true) {
		t.Fatal("not taken")
	}
	var ids []string
	for i, l := range strings.Split(strings.TrimSpace(in.String()), "\n") {
		var m struct{ UUID, Priority string }
		if json.Unmarshal([]byte(l), &m) != nil || len(m.UUID) != 36 || (m.Priority == "later") != (i == 1) {
			t.Fatal(l)
		}
		ids = append(ids, m.UUID)
	}
	done := func() { h.hear([]byte(`{"type":"result","result":"ok"}`)) }
	read := func(id string) { h.hear([]byte(`{"type":"user","isReplay":true,"uuid":"` + id + `"}`)) }
	read(ids[0])
	if done(); h.closed {
		t.Fatal("ended with a message unread")
	}
	read(ids[1])
	if done(); !h.closed || h.more("three", nil, false) {
		t.Fatal("goes on")
	}
}

// What the user says while it is at work is kept as an attachment. Not everything there is theirs.
func TestSaidMidway(t *testing.T) {
	line := func(rest string) []session.Message {
		return entry([]byte(`{"type":"attachment","uuid":"a","attachment":{"type":"queued_command","commandMode":"prompt",`+rest+`}}`), &calls{})
	}
	for rest, want := range map[string]string{
		`"prompt":"go left","origin":{"kind":"human"}`: "go left",
		`"prompt":"go left"`:                           "go left",
		`"prompt":[{"type":"image"},{"type":"text","text":"see"}],"origin":{"kind":"human"}`: "see",
		`"prompt":"From the user, through Ask Shalom: go left","origin":{"kind":"plugin"}`:   "go left",
		`"prompt":"The weather plugin says rain","origin":{"kind":"plugin"}`:                 "",
		`"prompt":"hello","origin":{"kind":"peer"},"isMeta":true`:                            "",
		`"prompt":"hello","origin":{"kind":"peer"}`:                                          "",
	} {
		got := ""
		for _, m := range line(rest) {
			got += m.Text
			if m.Role != session.RoleYou {
				t.Error(m.Role)
			}
		}
		if got != want {
			t.Errorf("%s: %q", rest, got)
		}
	}
	if m := entry([]byte(`{"type":"attachment","uuid":"a","attachment":{"type":"queued_command","commandMode":"task-notification","prompt":"done"}}`), &calls{}); len(m) != 0 {
		t.Error(m)
	}
}

// A message is shown as on its way until it is in the conversation, or won't get there any more.
func TestOnTheirWay(t *testing.T) {
	c := newClaude()
	now := time.Now()
	c.now = func() time.Time { return now }
	put := func() {
		c.given["a"] = []given{{Sent: session.Sent{Text: "one"}, at: now}, {Sent: session.Sent{Text: "two", Later: true}, at: now}}
	}
	put()
	if s := c.onTheirWay("a", "running", nil); len(s) != 2 || !s[1].Later {
		t.Fatal(s)
	}
	said := []session.Message{{Role: session.RoleYou, Text: "one", At: now.Format(time.RFC3339)}}
	if s := c.onTheirWay("a", "running", said); len(s) != 1 || s[0].Text != "two" {
		t.Fatal(s)
	}
	now = now.Add(time.Hour)
	if s := c.onTheirWay("a", "running", said); len(s) != 1 {
		t.Fatal("dropped while it works", s)
	}
	if s := c.onTheirWay("a", "idle", said); len(s) != 0 {
		t.Fatal(s)
	}
}

// One for later is taken back and given again, unless Claude has come to it.
func TestSooner(t *testing.T) {
	var in wire
	h := &host{in: &in, asks: func([]ask) {}}
	h.more("one", nil, true)
	h.more("two", nil, true)
	last := func() (m struct {
		UUID, Priority, Type string
		ID                   string `json:"request_id"`
		Request              struct {
			UUID string `json:"message_uuid"`
		}
	}) {
		all := strings.Split(strings.TrimSpace(in.String()), "\n")
		if err := json.Unmarshal([]byte(all[len(all)-1]), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	two := last().UUID
	if err := h.sooner("two"); err != nil || last().Request.UUID != two {
		t.Fatal(err, last())
	}
	h.hear([]byte(`{"type":"control_response","response":{"subtype":"success","request_id":"` + last().ID + `","response":{"cancelled":true}}}`))
	if m := last(); m.Type != "user" || m.Priority != "" || m.UUID == two || len(h.unread) != 2 {
		t.Fatal(m, h.unread)
	}
	_ = h.sooner("one")
	req := last()
	h.hear([]byte(`{"type":"control_response","response":{"subtype":"success","request_id":"` + req.ID + `","response":{"cancelled":false}}}`))
	if last().ID != req.ID || len(h.unread) != 2 {
		t.Fatal("sent twice")
	}
}

func TestSetModel(t *testing.T) {
	c, list, home := machine(t)
	dir := filepath.Join(c.c.desktop, "org", "user")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour)
	desktop := func(model string) {
		b, _ := json.Marshal(map[string]any{"sessionId": "local_1", "cliSessionId": "abcd-1", "title": "Docs", "cwd": home, "model": model, "effort": "medium"})
		if err := os.WriteFile(filepath.Join(dir, "local_1.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		at = at.Add(time.Second) // a change is seen by the time of the file
		_ = os.Chtimes(filepath.Join(dir, "local_1.json"), at, at)
		c.c.mu.Lock()
		c.c.at = time.Time{}
		c.c.mu.Unlock()
	}
	desktop("claude-opus-5-6")
	var jobs []job
	var live []string
	ends, says := make(chan error), error(nil)
	c.c.start = func(j job) (run, error) {
		jobs = append(jobs, j)
		return run{pid: 7, model: func(m, e string) error { live = append(live, m+"/"+e); return says }, wait: func() error { return <-ends }, stop: func() {}}, nil
	}
	is := func(want string) {
		t.Helper()
		ss, err := c.List(t.Context())
		if err != nil || len(ss) != 1 || ss[0].Model != want {
			t.Fatalf("%v %+v, want %s", err, ss, want)
		}
	}
	set := func(model, effort, fails string) {
		t.Helper()
		err := c.SetModel(t.Context(), "Docs", session.ModelPick{Model: model, Effort: effort})
		if (err == nil) != (fails == "") || err != nil && !strings.Contains(err.Error(), fails) {
			t.Fatalf("%s %s: %v", model, effort, err)
		}
	}
	is("claude-opus-5-6 (medium)")
	set("gpt", "", "no model")
	set("", "low", "no model")
	set("opus", "huge", "effort is one of")
	set("claude-opus-5-6", "high", "") // only the effort
	is("claude-opus-5-6 (high)")
	set("sonnet", "low", "")
	is("sonnet (low)")
	if err := c.Send(t.Context(), "Docs", "go on"); err != nil || jobs[0].model != "sonnet" || jobs[0].effort != "low" || live != nil {
		t.Fatal(err, jobs, live)
	}
	set("haiku", "high", "") // at work: told right away
	is("haiku (high)")
	says = errors.New("not found")
	set("fable", "", "not found")
	is("haiku (high)")
	says = errEnding
	set("fable", "max", "")
	is("fable (max)")
	if got := strings.Join(live, " "); got != "haiku/high fable/ fable/max" {
		t.Fatal(got)
	}
	ends <- nil
	desktop("claude-opus-5-5") // picked in Claude Desktop since
	is("claude-opus-5-5 (medium)")
	*list = []listed{{home, "home-4f", "abcd-1", 1, "idle", 9}}
	c.c.mu.Lock()
	c.c.at = time.Time{}
	c.c.mu.Unlock()
	c.c.turns = map[string]*turn{}
	set("sonnet", "", "open in Claude Desktop")
}

func TestTell(t *testing.T) {
	defer func(d time.Duration) { obeys = d }(obeys)
	obeys = 50 * time.Millisecond
	var in wire
	h := &host{in: &in, asks: func([]ask) {}}
	if err := h.model("sonnet", ""); err == nil || !strings.Contains(err.Error(), "didn't answer") {
		t.Fatal(err)
	}
	obeys = 2 * time.Second
	for _, x := range []struct{ answer, want string }{{`"subtype":"success"`, "<nil>"}, {`"subtype":"error","error":"Model 'x' not found"`, "Model 'x' not found"}} {
		h.mu.Lock()
		in.Reset()
		h.mu.Unlock()
		done := make(chan error, 1)
		go func() { done <- h.tell(map[string]any{"subtype": "set_model", "model": "x"}) }()
		var m struct {
			ID string `json:"request_id"`
		}
		for end := time.Now().Add(2 * time.Second); m.ID == "" && time.Now().Before(end); time.Sleep(time.Millisecond) {
			h.mu.Lock()
			_ = json.Unmarshal([]byte(in.String()), &m)
			h.mu.Unlock()
		}
		h.hear([]byte(`{"type":"control_response","response":{"request_id":"` + m.ID + `",` + x.answer + `}}`))
		if err := <-done; fmt.Sprint(err) != x.want {
			t.Fatal(err)
		}
	}
	h.closed = true
	if err := h.model("sonnet", "low"); !errors.Is(err, errEnding) {
		t.Fatal(err)
	}
}
