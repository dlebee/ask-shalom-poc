package claude

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
)

// talker stands in for Claude Code: it repeats messages, asks one thing for "ask", and is done with each.
const talker = `while IFS= read -r l; do case "$l" in
*'"type":"user"'*) id=$(printf %s "$l" | sed 's/.*"uuid":"\([^"]*\)".*/\1/'); echo '{"type":"user","isReplay":true,"uuid":"'$id'"}'
  case "$l" in *ask*) for n in 1 2; do echo '{"type":"control_request","request_id":"q'$n'","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"c'$n'"}}}'; done;; *) echo '{"type":"result","result":"ok"}';; esac;;
*'"request_id":"q2"'*) echo '{"type":"result","result":"ok"}';;
esac; done; echo ended >"$1"`

func wait(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !is(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never: " + what)
		}
	}
}

// The app is closed while a session asks two things, and one is answered. Opened again, it has the other question.
func TestLineOutlivesTheApp(t *testing.T) {
	c, list, home := machine(t)
	c.c.mods = filepath.Join(home, "mods")
	c.c.done = filepath.Join(home, "app", "handled.json")
	dir, ended := filepath.Join(c.c.linesDir(), "abcd-1"), filepath.Join(home, "ended")
	cmd := exec.Command("/bin/sh", "-c", talker, "sh", ended)
	l, err := connect(dir, cmd)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	said := func() string { b, _ := os.ReadFile(filepath.Join(dir, "out")); return string(b) }
	h := &host{in: l, asks: func([]ask) {}}
	if err := errors.Join(h.say(message(newID(), "ask me", nil, false))); err != nil {
		t.Fatal(err)
	}
	wait(t, "both questions", func() bool { return strings.Contains(said(), `"q2"`) })
	for _, line := range strings.Split(said(), "\n") {
		h.hear([]byte(line))
	}
	if err := h.open[0].reply(true, ""); err != nil {
		t.Fatal(err)
	}
	_, _ = l.in.Close(), l.said.Close() // the app is gone
	time.Sleep(100 * time.Millisecond)
	if !alive(cmd.Process.Pid) {
		t.Fatal("it ended with the app")
	}

	c.c.working("abcd-1", cmd.Process.Pid)
	*list = []listed{{home, "Docs", "abcd-1", 5, "waiting", cmd.Process.Pid}}
	now := func() session.Session {
		ss, err := c.List(t.Context())
		if err != nil || len(ss) != 1 {
			t.Fatal(err, ss)
		}
		return ss[0]
	}
	wait(t, "the second question", func() bool { s := now(); return s.State == "needs-you" && strings.Contains(s.Ask, "c2") })
	if s := now(); s.Owner != session.InShalom || s.AskThere {
		t.Fatalf("%+v", s)
	}
	c.c.mu.Lock()
	tt := c.c.turns["abcd-1"]
	c.c.mu.Unlock()
	if len(tt.asks) != 1 {
		t.Fatal("asked again", tt.asks)
	}
	if err := c.Answer(t.Context(), "Docs", true); err != nil {
		t.Fatal(err)
	}
	wait(t, "its end", func() bool { b, _ := os.ReadFile(ended); return string(b) == "ended\n" })
	*list = nil
	wait(t, "the folder to go", func() bool { _, err := os.Stat(dir); return err != nil })
	if out, _ := exec.Command("/bin/ps", "-p", fmt.Sprint(l.relay), "-o", "stat=").Output(); len(out) > 0 && !strings.HasPrefix(string(out), "Z") {
		t.Fatalf("still held: %s", out)
	}
	if _, err := os.Stat(c.c.runFile("abcd-1")); err == nil {
		t.Fatal("the run file stays")
	}
}

// What was done when the app opens again ends then, and what has ended meanwhile is cleared away.
func TestLineDoneMeanwhile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "x")
	cmd := exec.Command("/bin/sh", "-c", talker, "sh", "/dev/null")
	l, err := connect(dir, cmd)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	h := &host{in: l}
	_ = h.say(message(newID(), "go", nil, false))
	wait(t, "the answer", func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, "out"))
		return strings.Contains(string(b), "result")
	})
	_, _ = l.in.Close(), l.said.Close()
	r, err := takeUp(dir, func([]ask) {})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.wait(); err != nil {
		t.Fatal(err)
	}
	if r.more("too late", nil, false) || alive(cmd.Process.Pid) {
		t.Fatal("goes on")
	}
	if _, err := takeUp(dir, nil); err == nil {
		t.Fatal("taken up twice")
	}
}

func TestConsoleAndTerminal(t *testing.T) {
	c, list, home := machine(t)
	c.c.mods = filepath.Join(home, "mods")
	c.c.tty = func(pid int) bool { return pid == 50 }
	gone := map[int]bool{}
	var ended []int
	c.c.alive = func(pid int) bool { return pid > 0 && !gone[pid] }
	c.c.end = func(pid int) error { ended, gone[pid] = append(ended, pid), true; *list = nil; return nil }
	one := func() session.Session {
		t.Helper()
		ss, err := c.List(t.Context())
		if err != nil || len(ss) != 1 {
			t.Fatal(err, ss)
		}
		return ss[0]
	}
	is := func(state, owner, handover string, console bool) {
		t.Helper()
		if s := one(); s.State != state || s.Owner != owner || s.Handover != handover || s.Console != console || s.Name != "Docs" {
			t.Fatalf("%+v, want %s %q %q %v", s, state, owner, handover, console)
		}
	}
	at := func(pid int, status, name string) { *list = []listed{{home, name, "abcd-1", 5, status, pid}} }
	at(51, "idle", "Docs") // in an editor
	is("idle", session.InOther, "", false)
	if err := c.TakeOver(t.Context(), "Docs"); err == nil {
		t.Fatal("taken from an editor")
	}
	at(50, "busy", "Docs")
	is("running", session.InTerminal, session.CanHandOver, false)
	if err := c.TakeOver(t.Context(), "Docs"); err == nil || !strings.Contains(err.Error(), "still working") || ended != nil {
		t.Fatal(err, ended)
	}
	at(50, "idle", "Docs")
	if err := c.TakeOver(t.Context(), "Docs"); err != nil || !slices.Equal(ended, []int{50}) {
		t.Fatal(err, ended)
	}
	is(session.Asleep, session.InShalom, "", false)

	started := 0
	start := func(dir, command string) (int, error) {
		if started++; dir != home || !strings.HasPrefix(command, "clear; exec '/usr/bin/env'") || !strings.Contains(command, "'--resume' 'abcd-1'") || strings.Contains(command, "'-p'") {
			t.Fatal(dir, command)
		}
		return 60 + started, nil
	}
	open := func() {
		t.Helper()
		if _, err := c.Console(t.Context(), "Docs", start); err != nil {
			t.Fatal(err)
		}
	}
	open()
	open()
	if started != 1 {
		t.Fatal("two consoles")
	}
	is("idle", session.InShalom, "", true)
	at(61, "busy", "home-4f")
	is("running", session.InShalom, "", true)
	var in *target.ConsoleError
	if err := c.Stop(t.Context(), "Docs"); !errors.As(err, &in) || in.PID != 61 {
		t.Fatal("stop:", err)
	}
	var jobs []job
	ends := make(chan error)
	c.c.start = func(j job) (run, error) {
		jobs = append(jobs, j)
		return run{pid: 7, wait: func() error { return <-ends }}, nil
	}
	if err := c.Send(t.Context(), "Docs", "hi"); err == nil || !strings.Contains(err.Error(), "in its console") || len(jobs) != 0 {
		t.Fatal(err)
	}
	at(61, "idle", "home-4f")
	if err := c.Send(t.Context(), "Docs", "hi"); err != nil || len(jobs) != 1 || ended[len(ended)-1] != 61 { // the console makes room
		t.Fatal(err, jobs, ended)
	}
	is("running", session.InShalom, "", false)
	if _, err := c.Console(t.Context(), "Docs", start); err == nil || !strings.Contains(err.Error(), "at work") {
		t.Fatal(err)
	}
	ends <- nil
	wait(t, "idle", func() bool { return one().State == "idle" })
	open()
	at(62, "idle", "x")
	if err := c.SetModel(t.Context(), "Docs", session.ModelPick{Model: "sonnet"}); err != nil || ended[len(ended)-1] != 62 {
		t.Fatal(err, ended)
	}
	is(session.Asleep, session.InShalom, "", false)
}

// A session that Ask Shalom lost the line to is its own all the same, and its model can be picked.
func TestLostLine(t *testing.T) {
	c, list, home := machine(t)
	c.c.mods = filepath.Join(home, "mods")
	c.c.working("abcd-1", 9)
	*list = []listed{{home, "Docs", "abcd-1", 5, "busy", 9}}
	ss, err := c.List(t.Context())
	if err != nil || ss[0].Owner != session.InShalom || ss[0].State != "running" {
		t.Fatal(err, ss)
	}
	if err := c.SetModel(t.Context(), "Docs", session.ModelPick{Model: "sonnet"}); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(t.Context(), "Docs", "hi"); err == nil || !strings.Contains(err.Error(), "before Ask Shalom was restarted") {
		t.Fatal(err)
	}
	stopped := 0
	c.c.stop = func(pid int) error { stopped = pid; return nil }
	if err := c.Stop(t.Context(), "Docs"); err != nil || stopped != 9 {
		t.Fatal(err, stopped)
	}
}
