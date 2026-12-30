package claude

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

func TestStart(t *testing.T) {
	c, list, home := machine(t)
	_ = os.MkdirAll(filepath.Join(home, "shop"), 0o755)
	*list = []listed{}
	jobs, ends, told := make(chan job, 9), make(chan error, 9), make(chan string, 1)
	c.c.start = func(j job) (run, error) {
		jobs <- j
		return run{pid: 7, wait: func() error { return <-ends }, stop: func() { ends <- os.ErrClosed }, asks: func(m string) error { told <- m; return nil }}, nil
	}
	if _, err := c.Start(t.Context(), session.StartRequest{Name: "x"}); err == nil {
		t.Error("started with nothing to do")
	}
	if _, err := c.Start(t.Context(), session.StartRequest{Prompt: "x", Pick: &session.ModelPick{Model: "nonsense"}}); err == nil {
		t.Error("started on no model")
	}
	s, err := c.Start(t.Context(), session.StartRequest{Prompt: "Count the pages", Workspace: "shop"})
	if err != nil || s.Name != "Count the pages" {
		t.Fatalf("%+v %v", s, err)
	}
	j := <-jobs
	args := strings.Join(j.args(), " ")
	if j.dir != filepath.Join(home, "shop") || j.text != "Count the pages" || strings.Contains(args, "--resume") || strings.Contains(args, "--fork-session") || !strings.Contains(args, "--permission-mode auto") || !strings.Contains(args, "--session-id "+j.fork+" --name Count the pages") {
		t.Fatalf("%+v %s", j, args)
	}
	*list = []listed{{j.dir, "Count the pages", j.fork, 1, "busy", 7}}
	if ss, _ := c.List(t.Context()); len(ss) != 1 || ss[0].State != "running" || ss[0].Owner != "shalom" {
		t.Fatalf("%+v", ss)
	}
	// How much it asks changes at once, and stays for its next run.
	if ss, _ := c.List(t.Context()); ss[0].Asks != session.AsksNever {
		t.Errorf("asks %q", ss[0].Asks)
	}
	if err := c.SetAsks(t.Context(), "Count the pages", "bypassPermissions"); err == nil {
		t.Error("took a mode without any check")
	}
	if err := c.SetAsks(t.Context(), "Count the pages", session.AsksAlways); err != nil || <-told != session.AsksAlways {
		t.Fatal(err)
	}
	if ss, _ := c.List(t.Context()); ss[0].Asks != session.AsksAlways {
		t.Errorf("asks %q", ss[0].Asks)
	}
	if err := c.Stop(t.Context(), "Count the pages"); err != nil {
		t.Fatal(err)
	}
	*list = []listed{}
	for i := 0; ; i++ {
		ss, _ := c.List(t.Context())
		if len(ss) == 1 && ss[0].State != "running" && ss[0].State != "failed" {
			break
		}
		if i > 200 {
			t.Fatalf("%+v", ss)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := c.Send(t.Context(), "Count the pages", "again"); err != nil {
		t.Fatal(err)
	}
	if n := <-jobs; n.id != j.fork || n.fork != "" || n.mode != session.AsksAlways {
		t.Fatalf("%+v", n)
	}
	ends <- nil
}

func TestFork(t *testing.T) {
	c, list, home := machine(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "conf"))
	dir := filepath.Join(c.c.desktop, "org", "user")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "local_1.json"), []byte(`{"sessionId":"local_1","cliSessionId":"abcd-1","title":"Docs","cwd":"`+home+`","model":"m","effort":"low","permissionMode":"plan"}`), 0o600)
	*list = []listed{}
	jobs, ends := make(chan job, 9), make(chan error)
	c.c.start = func(j job) (run, error) {
		jobs <- j
		return run{pid: 7, wait: func() error { return <-ends }, stop: func() {}}, nil
	}
	for _, x := range [][3]string{{"", "A", "b"}, {"nobody", "A", "b"}, {"abcd-1", "", "b"}, {"abcd-1", "A", " "}, {"abcd-1", "Docs", "b"}} {
		if _, err := c.Fork(t.Context(), x[0], x[1], x[2]); err == nil {
			t.Errorf("%v was started", x)
		}
	}
	name, err := c.Fork(t.Context(), "abcd-1", "Try  A/B", "Count to three")
	if err != nil || name != "Try A-B" {
		t.Fatal(name, err)
	}
	j := <-jobs
	args := strings.Join(j.args(), " ")
	if j.id != "abcd-1" || j.mode != "plan" || j.model != "m" || j.dir != home || !strings.Contains(j.text, "Count to three") || !strings.Contains(args, "--resume abcd-1 ") || !strings.Contains(args, "--fork-session --session-id "+j.fork+" --name Try A-B") {
		t.Fatalf("%+v %s", j, args)
	}
	*list = []listed{{home, "Try A-B", j.fork, 1, "busy", 7}}
	ss, err := c.List(t.Context())
	i := slices.IndexFunc(ss, func(s session.Session) bool { return s.Name == "Try A-B" })
	if err != nil || len(ss) != 2 || i < 0 || ss[i].Parent != "Docs" || ss[i].State != "running" || ss[i].Owner != "shalom" {
		t.Fatalf("%v %+v", err, ss)
	}
	// Done: it stays, asleep under its parent, which gets its last words.
	said := filepath.Join(home, "conf", "projects", "x", j.fork+".jsonl")
	_ = os.MkdirAll(filepath.Dir(said), 0o755)
	_ = os.WriteFile(said, []byte(`{"type":"assistant","uuid":"u1","timestamp":"2026-01-01T00:00:00Z","message":{"role":"assistant","content":[{"type":"text","text":"One, two, three."}]}}`+"\n"), 0o600)
	*list = []listed{}
	ends <- nil
	select {
	case back := <-jobs:
		if back.id != "abcd-1" || back.fork != "" || !strings.Contains(back.text, "One, two, three.") || !strings.HasPrefix(back.text, "From Ask Shalom, not from the user") {
			t.Fatalf("%+v", back)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no report")
	}
	ends <- nil
	if to, err := c.Rename(t.Context(), "Try A-B", "Counting"); err != nil || to != "Counting" {
		t.Fatal(to, err)
	}
	if err := c.Send(t.Context(), "Counting", "and four"); err != nil {
		t.Fatal(err)
	}
	if n := <-jobs; n.id != j.fork || n.fork != "" || n.mode != "plan" || n.dir != home {
		t.Fatalf("%+v", n)
	}
	ends <- nil
}

// TestOwed: a fork got done while the app was closed. Its report comes once, when the app is open again.
func TestOwed(t *testing.T) {
	c, list, home := machine(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "conf"))
	dir := filepath.Join(c.c.desktop, "org", "user")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "local_1.json"), []byte(`{"sessionId":"local_1","cliSessionId":"abcd-1","title":"Docs","cwd":"`+home+`","lastActivityAt":`+strconv.FormatInt(time.Now().UnixMilli(), 10)+`}`), 0o600)
	said := filepath.Join(home, "conf", "projects", "x", "ef-2.jsonl")
	_ = os.MkdirAll(filepath.Dir(said), 0o755)
	_ = os.WriteFile(said, []byte(`{"type":"assistant","uuid":"u1","timestamp":"2026-01-01T00:00:00Z","message":{"role":"assistant","content":[{"type":"text","text":"All counted."}]}}`+"\n"), 0o600)
	r := record{ID: forkIDs + "ef-2", Claude: "ef-2", Title: "Counter", CWD: home, ActiveAt: time.Now().UnixMilli()}
	r.Spawned.From, r.Spawned.Wake = "local_1", true
	if err := c.c.keepForks([]record{r}); err != nil {
		t.Fatal(err)
	}
	jobs := make(chan job, 9)
	c.c.start = func(j job) (run, error) {
		jobs <- j
		return run{pid: 7, wait: func() error { return nil }, stop: func() {}}, nil
	}
	look := func() {
		if _, err := c.List(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	*list = []listed{{home, "Counter", "ef-2", 1, "busy", 7}} // it goes on without the app
	look()
	time.Sleep(50 * time.Millisecond)
	if len(jobs) > 0 {
		t.Fatal("a report before it is done")
	}
	*list = []listed{}
	look()
	select {
	case j := <-jobs:
		if j.id != "abcd-1" || !strings.Contains(j.text, "All counted.") {
			t.Fatalf("%+v", j)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no report")
	}
	look()
	time.Sleep(50 * time.Millisecond)
	if len(jobs) > 0 {
		t.Error("the report came twice")
	}
}
