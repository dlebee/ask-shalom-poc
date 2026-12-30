package runs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type state struct {
	Output string
	Over   bool
	Code   int
}

func until(t *testing.T, a *All, id string, ok func(state) bool) (s state) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	for at := int64(0); ; {
		c, err := a.Read(ctx, id, at)
		if err != nil {
			t.Fatalf("%v, still %+v", err, s)
		}
		s, at = state{s.Output + strings.ReplaceAll(string(c.Data), "\r\n", "\n"), c.Over, c.Code}, c.At
		if ok(s) {
			return s
		}
		if c.Over {
			t.Fatalf("over: %+v", s)
		}
	}
}

func over(s state) bool { return s.Over }

func TestRun(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	a, dir := &All{}, t.TempDir()
	dir, _ = filepath.EvalSymlinks(dir)
	start := func(c string) string {
		id, err := a.Start(dir, c, 90, 30)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	if s := until(t, a, start("pwd; echo one && printf 'a\\rb\\n'; exit 3"), over); s.Code != 3 || !strings.Contains(s.Output, dir+"\none\na\rb") {
		t.Errorf("%+v", s)
	}
	id := start("printf 'Go on? '; read x; echo got $x")
	until(t, a, id, func(s state) bool { return strings.Contains(s.Output, "Go on?") })
	if err := a.Write(id, "yes\r"); err != nil {
		t.Fatal(err)
	}
	if s := until(t, a, id, over); s.Code != 0 || !strings.Contains(s.Output, "got yes") {
		t.Errorf("%+v", s)
	}
	id = start("stty -echo; printf 'Password: '; read x; stty echo; echo; echo ${#x} long")
	until(t, a, id, func(s state) bool { return strings.Contains(s.Output, "Password:") })
	_ = a.Write(id, "hunter2\r")
	if s := until(t, a, id, over); strings.Contains(s.Output, "hunter2") || !strings.Contains(s.Output, "7 long") {
		t.Errorf("%+v", s)
	}
	for _, c := range []string{"echo up; sleep 60; echo no", "trap '' INT; echo up; sleep 60; echo no"} {
		id = start(c)
		until(t, a, id, func(s state) bool { return strings.Contains(s.Output, "up") })
		if err := a.Stop(id); err != nil {
			t.Fatal(err)
		}
		if s := until(t, a, id, over); s.Code != -1 || strings.Contains(s.Output, "no") {
			t.Errorf("%q: %+v", c, s)
		}
	}
	id = start("stty size; read x; stty size; test -t 1 && echo $TERM")
	until(t, a, id, func(s state) bool { return strings.Contains(s.Output, "30 90") })
	if err := a.Resize(id, 70, 10); err != nil {
		t.Fatal(err)
	}
	_ = a.Write(id, "\r")
	if s := until(t, a, id, over); !strings.Contains(s.Output, "10 70\nxterm-256color") {
		t.Errorf("%+v", s)
	}
	id = start("head -c 400000 /dev/zero | tr '\\0' x; echo end") // only the last part is kept
	until(t, a, id, over)
	if c, err := a.Read(t.Context(), id, 0); err != nil || len(c.Data) != most || c.At < 400000 || !strings.HasSuffix(string(c.Data), "xend\r\n") {
		t.Errorf("%v %d %d", err, len(c.Data), c.At)
	}
	for _, bad := range []string{" ", "echo a\x1b[2K", "echo \u202etxt"} {
		if _, err := a.Start(dir, bad, 80, 24); err == nil {
			t.Errorf("%q ran", bad)
		}
	}
	if _, err := a.Start(filepath.Join(dir, "none"), "true", 80, 24); err == nil {
		t.Error("ran in no folder")
	}
}

// TestOwnShell: with the user's own shell and settings.
func TestOwnShell(t *testing.T) {
	if os.Getenv("SHELL") == "" {
		t.Skip()
	}
	a := &All{}
	id, err := a.Start(t.TempDir(), "echo it works; command -v git", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if s := until(t, a, id, over); s.Code != 0 || !strings.Contains(s.Output, "it works") {
		t.Errorf("%+v", s)
	}
	id, _ = a.Start(t.TempDir(), "echo up; sleep 60; echo no", 80, 24)
	until(t, a, id, func(s state) bool { return strings.Contains(s.Output, "up") })
	_ = a.Stop(id)
	if s := until(t, a, id, over); s.Code != -1 || strings.Contains(s.Output, "no\n") || strings.HasSuffix(s.Output, "no") {
		t.Errorf("%+v", s)
	}
}
