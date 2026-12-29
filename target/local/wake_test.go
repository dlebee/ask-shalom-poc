package local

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
	c.c.start = func(j job) (run, error) {
		jobs = append(jobs, j)
		return run{pid: 7, wait: func() error { return <-ends }, stop: func() { stopped++; go func() { ends <- errors.New("terminated") }() }}, nil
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
	if err := c.Send(t.Context(), "Docs", "and more"); err == nil || !strings.Contains(err.Error(), "still working") {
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
		if got != want || !slices.Contains(args, "--add-dir=/other") {
			t.Errorf("%q: %q", mode, args)
		}
	}
}
