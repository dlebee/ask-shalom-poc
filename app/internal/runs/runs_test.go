package runs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func until(t *testing.T, a *All, id string, ok func(State) bool) State {
	t.Helper()
	var s State
	for t0 := time.Now(); time.Since(t0) < 15*time.Second; time.Sleep(20 * time.Millisecond) {
		s, _ = a.State(id)
		if ok(s) {
			return s
		}
	}
	t.Fatalf("still %+v", s)
	return s
}

func over(s State) bool { return s.Over }

func TestRun(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	a, dir := &All{}, t.TempDir()
	dir, _ = filepath.EvalSymlinks(dir)
	start := func(c string) string {
		id, err := a.Start(dir, c)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	if s := until(t, a, start("pwd; echo one && printf 'a\\rb\\n'; exit 3"), over); s.Code != 3 || !strings.Contains(s.Output, dir+"\none\nb") {
		t.Errorf("%+v", s)
	}
	id := start("printf 'Go on? '; read x; echo got $x")
	until(t, a, id, func(s State) bool { return strings.Contains(s.Output, "Go on?") })
	if err := a.Type(id, "yes"); err != nil {
		t.Fatal(err)
	}
	if s := until(t, a, id, over); s.Code != 0 || !strings.Contains(s.Output, "got yes") {
		t.Errorf("%+v", s)
	}
	id = start("stty -echo; printf 'Password: '; read x; stty echo; echo; echo ${#x} long")
	until(t, a, id, func(s State) bool { return s.Secret && strings.Contains(s.Output, "Password:") })
	_ = a.Type(id, "hunter2")
	if s := until(t, a, id, over); strings.Contains(s.Output, "hunter2") || !strings.Contains(s.Output, "7 long") {
		t.Errorf("%+v", s)
	}
	for _, c := range []string{"echo up; sleep 60; echo no", "trap '' INT; echo up; sleep 60; echo no"} {
		id = start(c)
		until(t, a, id, func(s State) bool { return strings.Contains(s.Output, "up") })
		if err := a.Stop(id); err != nil {
			t.Fatal(err)
		}
		if s := until(t, a, id, over); s.Code != -1 || strings.Contains(s.Output, "no") {
			t.Errorf("%q: %+v", c, s)
		}
	}
	for _, bad := range []string{" ", "echo a\x1b[2K", "echo \u202etxt"} {
		if _, err := a.Start(dir, bad); err == nil {
			t.Errorf("%q ran", bad)
		}
	}
	if _, err := a.Start(filepath.Join(dir, "none"), "true"); err == nil {
		t.Error("ran in no folder")
	}
}

// TestOwnShell: with the user's own shell and settings.
func TestOwnShell(t *testing.T) {
	if os.Getenv("SHELL") == "" {
		t.Skip()
	}
	a := &All{}
	id, err := a.Start(t.TempDir(), "echo it works; command -v git")
	if err != nil {
		t.Fatal(err)
	}
	if s := until(t, a, id, over); s.Code != 0 || !strings.Contains(s.Output, "it works") {
		t.Errorf("%+v", s)
	}
	id, _ = a.Start(t.TempDir(), "echo up; sleep 60; echo no")
	until(t, a, id, func(s State) bool { return strings.Contains(s.Output, "up") })
	_ = a.Stop(id)
	if s := until(t, a, id, over); s.Code != -1 || strings.Contains(s.Output, "no\n") || strings.HasSuffix(s.Output, "no") {
		t.Errorf("%+v", s)
	}
}
