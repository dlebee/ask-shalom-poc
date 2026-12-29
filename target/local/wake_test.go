package local

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
	b, _ := json.Marshal(map[string]any{"sessionId": "local_1", "cliSessionId": "abcd-1", "title": "Docs", "cwd": home, "model": "claude-x", "effort": "low"})
	if err := os.WriteFile(filepath.Join(dir, "local_1.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	type end struct {
		asked int
		err   error
	}
	var jobs []job
	ends := make(chan end)
	c.c.start = func(j job) (func() (int, error), error) {
		jobs = append(jobs, j)
		return func() (int, error) { e := <-ends; return e.asked, e.err }, nil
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
	if want := (job{"abcd-1", home, "claude-x", "low", "go on"}); len(jobs) != 1 || jobs[0] != want {
		t.Fatalf("%+v", jobs)
	}
	is("running", "")
	*list = []listed{{home, "home-4f", "abcd-1", 1, "busy", 7}} // claude lists it too, under a name of its own
	is("running", "")
	if err := c.Send(t.Context(), "Docs", "and more"); err == nil || !strings.Contains(err.Error(), "still working") {
		t.Fatal(err)
	}
	*list = nil
	ends <- end{}
	is("idle", "")
	for _, e := range []end{{2, nil}, {0, errors.New("Not logged in")}} {
		if err := c.Send(t.Context(), "Docs", "again"); err != nil {
			t.Fatal(err)
		}
		is("running", "")
		ends <- e
		if e.err != nil {
			is("failed", "Not logged in")
		} else {
			is("idle", "needed your approval")
		}
	}
	*list = []listed{{home, "Docs", "abcd-1", 1, "idle", 8}} // the owner opens it in Claude
	is("idle", CantReceive)
	if err := c.Send(t.Context(), "Docs", "hi"); err == nil || !strings.Contains(err.Error(), "is open in Claude") || len(jobs) != 3 {
		t.Fatalf("%v %d", err, len(jobs))
	}
	*list = nil
	is("asleep", "")
}

func TestOutcome(t *testing.T) {
	for _, c := range []struct {
		out, errs string
		err       error
		asked     int
		why       string
	}{
		{`{"type":"result","is_error":false,"result":"ok","permission_denials":[]}`, "", nil, 0, ""},
		{`[{"type":"system"},{"type":"result","result":"ok","permission_denials":[{},{}]}]`, "", nil, 2, ""},
		{`{"type":"result","is_error":true,"result":"Not logged in\nmore"}`, "", errors.New("exit 1"), 0, "Not logged in"},
		{``, "No conversation found\n", errors.New("exit 1"), 0, "No conversation found"},
		{``, "", errors.New("exit 1"), 0, "exit 1"},
	} {
		asked, err := outcome([]byte(c.out), c.errs, c.err)
		if asked != c.asked || (err != nil && err.Error() != c.why) || (err == nil && c.why != "") {
			t.Errorf("%q: %d %v", c.out, asked, err)
		}
	}
}
