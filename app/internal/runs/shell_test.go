package runs

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestShell(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("PS1", "ready> ")
	t.Setenv("CLAUDE_SECRET", "x")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var a All
	defer a.Close()
	if _, err := a.Shell(filepath.Join(dir, "gone"), 80, 24); err == nil {
		t.Fatal("a shell in no folder")
	}
	id, err := a.Shell(dir, 90, 30)
	if err != nil {
		t.Fatal(err)
	}
	two, err := a.Shell(dir, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	say := func(keys string) {
		t.Helper()
		if err := a.Write(id, keys); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(8 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("not in time: " + what)
			}
		}
	}
	say("pwd; stty size; echo s=$CLAUDE_SECRET.\r")
	until(t, &a, id, func(s state) bool {
		return strings.Contains(s.Output, "\n"+dir+"\n") && strings.Contains(s.Output, "30 90") && strings.Contains(s.Output, "s=.") &&
			strings.HasSuffix(s.Output, "$ ") // the Mac's old bash sets the size it knew once more until it asks again
	})
	if err := a.Resize(id, 100, 40); err != nil {
		t.Fatal(err)
	}
	say("stty size\r")
	until(t, &a, id, func(s state) bool { return strings.Contains(s.Output, "40 100") })
	wait("quiet", func() bool { return !a.Busy(id) })
	say("sleep 60\r")
	wait("busy", func() bool { return a.Busy(id) })
	pid := a.PID(id)
	if err := a.Stop(id); err != nil {
		t.Fatal(err)
	}
	wait("stopped", func() bool { return a.PID(id) == 0 && syscall.Kill(pid, 0) != nil })
	if a.Busy(id) || a.PID(two) == 0 {
		t.Fatal("the other one went too")
	}
}
