package claude

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

func TestHandover(t *testing.T) {
	c, list, home := machine(t)
	c.c.mods = filepath.Join(home, "mods")
	shown := make(chan string, 9)
	c.c.show = func(url string) error { shown <- url; return nil }
	write := func(f, b string) {
		t.Helper()
		f = filepath.Join(home, f)
		if err := errors.Join(os.MkdirAll(filepath.Dir(f), 0o755), os.WriteFile(f, []byte(b), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	write("desktop/o/u/local_1.json", fmt.Sprintf(`{"sessionId":"local_1","cliSessionId":"abcd-1","title":"Docs","cwd":%q}`, home))
	theirs := func(status string) { c.c.at = time.Time{}; *list = []listed{{home, "Docs", "abcd-1", 5, status, 9}} }
	is := func(state, handover string) {
		t.Helper()
		c.c.mu.Lock()
		c.c.at = time.Time{}
		c.c.mu.Unlock()
		ss, err := c.List(t.Context())
		if err != nil || len(ss) != 1 || ss[0].State != state || ss[0].Handover != handover {
			t.Fatalf("%v %+v, want %s %q", err, ss, state, handover)
		}
		owner := session.InDesktop
		if handover == session.HandedOver {
			owner = session.InShalom
		} else if state == session.Asleep {
			owner = ""
		}
		if ss[0].Owner != owner {
			t.Fatalf("%+v, want it to be of %q", ss[0], owner)
		}
	}
	fails := func(err error, why string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), why) {
			t.Fatalf("%v, want %s", err, why)
		}
	}
	theirs("idle")
	write("mods/abcd-1.json", `{"id":"abcd-1","pid":9,"can":"archive"}`) // a link of before
	is("idle", "")
	fails(c.TakeOver(t.Context(), "Docs"), "can't be taken over")
	write("mods/abcd-1.json", `{"id":"abcd-1","pid":9,"can":"archive handover"}`)
	is("idle", session.CanHandOver)
	theirs("busy")
	fails(c.TakeOver(t.Context(), "Docs"), "still working")
	theirs("waiting")
	fails(c.TakeOver(t.Context(), "Docs"), "asking you something")
	theirs("idle")

	// The link's part: how is what it leaves, and wait how long the user takes.
	link := func(wait time.Duration, yes bool) {
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			f, _ := filepath.Glob(filepath.Join(home, "mods", "abcd-1.in", "*.handover"))
			if len(f) != 1 {
				continue
			}
			_ = os.Remove(f[0])
			time.Sleep(wait)
			at := strings.TrimSuffix(f[0], ".handover")
			if yes {
				write("mods/abcd-1.shalom", "")
				_ = os.WriteFile(at+".done", nil, 0o600)
			} else {
				_ = os.WriteFile(at+".refused", []byte("you kept it in Claude"), 0o600)
			}
			return
		}
	}
	go link(0, false)
	fails(c.TakeOver(t.Context(), "Docs"), "you kept it")
	if len(shown) != 0 {
		t.Fatal("Claude opened for nothing")
	}
	go link(700*time.Millisecond, true)
	if err := c.TakeOver(t.Context(), "Docs"); err != nil {
		t.Fatal(err)
	}
	if len(shown) != 1 || <-shown != "claude://code/continue?session=local_1" {
		t.Fatal("Claude wasn't opened")
	}
	is("idle", session.HandedOver) // also while Claude has a process for it

	var jobs []job
	ends := make(chan error)
	c.c.start = func(j job) (run, error) {
		jobs = append(jobs, j)
		return run{pid: 7, wait: func() error { return <-ends }, stop: func() { t.Error("stopped") }}, nil
	}
	if err := c.Send(t.Context(), "Docs", "go on"); err != nil || len(jobs) != 1 || jobs[0].id != "abcd-1" {
		t.Fatal(err, jobs)
	}
	if b, _ := os.ReadFile(c.c.runFile("abcd-1")); string(b) != "7" {
		t.Fatalf("%q", b)
	}
	for _, l := range [][]listed{{{home, "Docs", "abcd-1", 5, "idle", 9}, {home, "x", "abcd-1", 6, "busy", 7}}, {{home, "x", "abcd-1", 6, "busy", 7}, {home, "Docs", "abcd-1", 8, "idle", 9}}, nil} {
		*list = l
		is("running", session.HandedOver) // ours counts, and goes on
	}
	turns := c.c.turns // Ask Shalom is restarted while it works: nobody else may go on with it
	*list, c.c.turns = []listed{{home, "x", "abcd-1", 6, "busy", 7}}, map[string]*turn{}
	is("running", session.HandedOver)
	fails(c.Send(t.Context(), "Docs", "and this"), "before Ask Shalom was restarted")
	for _, l := range [][]listed{{{home, "Docs", "abcd-1", 5, "idle", 9}, {home, "x", "abcd-1", 6, "busy", 7}}, {{home, "x", "abcd-1", 6, "busy", 7}, {home, "Docs", "abcd-1", 8, "idle", 9}}} {
		*list = l // also with Claude's own process for it
		is("running", session.HandedOver)
	}
	if err := c.SetModel(t.Context(), "Docs", session.ModelPick{Model: "sonnet"}); err != nil {
		t.Fatal(err)
	}
	if ss, _ := c.List(t.Context()); !strings.HasPrefix(ss[0].Model, "sonnet") {
		t.Fatalf("%+v", ss)
	}
	if len(jobs) != 1 {
		t.Fatal("started twice")
	}
	*list, c.c.turns = nil, turns
	fails(c.GiveBack(t.Context(), "Docs"), "still at work")
	_, err := c.Archive(t.Context(), "Docs")
	fails(err, "Give it back")
	ends <- nil
	for i := 0; i < 100 && c.c.taken("abcd-1"); i++ {
		if _, err := os.Stat(c.c.runFile("abcd-1")); err != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	is("idle", session.HandedOver)
	if err := c.GiveBack(t.Context(), "Docs"); err != nil {
		t.Fatal(err)
	}
	*list = nil
	is(session.Asleep, "")
	theirs("idle")
	is("idle", session.CanHandOver)
}
