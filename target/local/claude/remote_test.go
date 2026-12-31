package claude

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

// remoteLine is the last request of that kind it was sent.
func remoteLine(t *testing.T, h *host, in *wire) (id string, req map[string]any) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		h.mu.Lock()
		lines := strings.Split(strings.TrimSpace(in.String()), "\n")
		h.mu.Unlock()
		var m struct {
			ID      string         `json:"request_id"`
			Request map[string]any `json:"request"`
		}
		if json.Unmarshal([]byte(lines[len(lines)-1]), &m) == nil && m.Request["subtype"] == remoteAsk {
			return m.ID, m.Request
		}
	}
	t.Fatal("never asked for")
	return
}

// While it is connected it stays after its answers, and a session that is gone there is made anew.
func TestRemote(t *testing.T) {
	var in wire
	h := &host{in: &in, asks: func([]ask) {}}
	type came struct {
		at  string
		err error
	}
	done := make(chan came, 1)
	set := func(on bool, again string) {
		go func() { at, err := h.remote(on, "Mine", again); done <- came{at, err} }()
	}
	set(true, "old")
	id, req := remoteLine(t, h, &in)
	if req["enabled"] != true || req["name"] != "Mine" || req["reattach_session_id"] != "old" {
		t.Fatal(req)
	}
	h.hear([]byte(`{"type":"control_response","response":{"subtype":"error","request_id":"` + id + `","error":"no such session"}}`))
	for was := id; id == was; {
		id, req = remoteLine(t, h, &in)
	}
	if req["reattach_session_id"] != nil {
		t.Fatal(req)
	}
	h.hear([]byte(`{"type":"control_response","response":{"subtype":"success","request_id":"` + id + `","response":{"bridge_session_id":"new"}}}`))
	if c := <-done; c.at != "new" || c.err != nil {
		t.Fatal(c)
	}
	if h.hear([]byte(`{"type":"result","result":"ok"}`)); h.closed {
		t.Fatal("it ended, so nobody can write to it")
	}
	if !h.settle() || !h.closed {
		t.Fatal("it stays when something else is to go on with it")
	}

	h = &host{in: &in, asks: func([]ask) {}, past: true} // after a restart of the app
	h.recall([]byte(`{"type":"control_request","request_id":"x","request":{"subtype":"remote_control","enabled":true}}`))
	if !h.reached {
		t.Fatal("forgotten")
	}
	h.recall([]byte(`{"type":"control_request","request_id":"y","request":{"subtype":"remote_control","enabled":false}}`))
	if h.reached {
		t.Fatal("still on")
	}
}

func TestSetRemote(t *testing.T) {
	c, list, home := machine(t)
	_ = os.MkdirAll(filepath.Join(home, "shop"), 0o755)
	*list = []listed{}
	jobs, ends := make(chan job, 9), make(chan error, 9)
	var why error
	calls := []string{}
	c.c.start = func(j job) (run, error) {
		jobs <- j
		return run{pid: 7, wait: func() error { return <-ends }, stop: func() { ends <- os.ErrClosed }, settle: func() bool { return false },
			remote: func(on bool, name, again string) (string, error) {
				calls = append(calls, map[bool]string{true: "on ", false: "off "}[on]+name+" "+again)
				return "there-1", why
			}}, nil
	}
	if _, err := c.Start(t.Context(), session.StartRequest{Prompt: "Count the pages", Workspace: "shop"}); err != nil {
		t.Fatal(err)
	}
	j := <-jobs
	if j.remote != nil {
		t.Fatal("connected without being asked to")
	}
	*list = []listed{{j.dir, "Count the pages", j.fork, 1, "busy", 7}}
	is := func(remote, reason string) {
		t.Helper()
		c.c.mu.Lock()
		c.c.at = time.Time{}
		c.c.mu.Unlock()
		if ss, _ := c.List(t.Context()); len(ss) != 1 || ss[0].Remote != remote || ss[0].RemoteWhy != reason {
			t.Fatalf("%+v", ss)
		}
	}
	is(session.RemoteOff, "")
	why = errors.New("turned off by your organization")
	if err := c.SetRemote(t.Context(), "Count the pages", true); err == nil || !strings.Contains(err.Error(), "your organization") {
		t.Fatal(err)
	}
	is(session.RemoteOff, "")
	why = nil
	if err := c.SetRemote(t.Context(), "Count the pages", true); err != nil {
		t.Fatal(err)
	}
	is(session.RemoteOn, "")
	r := c.c.remoteOf(j.fork)
	if r == nil || r.again != "there-1" {
		t.Fatalf("%+v", r)
	}
	r.came("", errors.New("no sign-in"))
	is(session.RemoteOn, "no sign-in")
	r.came("there-2", nil)
	if is(session.RemoteOn, ""); c.c.remoteOf(j.fork).again != "there-2" {
		t.Error("the new one isn't kept")
	}
	if err := c.SetRemote(t.Context(), "Count the pages", false); err != nil || c.c.remoteOf(j.fork) != nil || calls[len(calls)-1] != "off Count the pages there-2" {
		t.Fatal(err, calls)
	}
	if args := strings.Join(job{id: "x", remote: &remoteJob{}}.consoleArgs(), " "); !strings.Contains(args, "--chrome --remote-control --append-system-prompt") {
		t.Error(args)
	}
	ends <- nil
}
