package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/session"
)

func TestPagePath(t *testing.T) {
	for in, ok := range map[string]bool{"/w/a report.html": true, "/w/a.htm": true, "a.html": false, "/w/a.sh": false, "/h/.ssh/a.html": false, "": false, "/w/a\n.html": false} {
		if got := page(in) != ""; got != ok {
			t.Errorf("%q: %v", in, got)
		}
	}
}

// The agent puts a page on its pane; the service says when the file changes, where it owns the tmux
// server (Kevaso) and where it doesn't (Kubernetes).
func TestPageOnPane(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("no tmux here")
	}
	for _, own := range []bool{true, false} {
		t.Run(map[bool]string{true: "own", false: "sidecar"}[own], func(t *testing.T) {
			t.Parallel()
			ctx, dir := t.Context(), t.TempDir()
			tm := Tmux{Socket: filepath.Join(dir, "s")}
			script := filepath.Join(dir, program.PaneCommand)
			if err := os.WriteFile(script, program.PaneScript, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := tm.EnsureServer(ctx); err != nil {
				t.Fatal(err)
			}
			defer exec.Command("tmux", "-S", tm.Socket, "kill-server").Run()
			s, err := New(Config{Program: echoer{}, Tmux: tm, OwnServer: own, Workdir: dir, Poll: 100 * time.Millisecond})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Start(ctx, session.StartRequest{Name: "main"}); err != nil {
				t.Fatal(err)
			}
			go s.Run(ctx)
			pane := func(args ...string) (string, error) {
				cmd := exec.Command(script, args...)
				cmd.Dir, cmd.Env = dir, append(os.Environ(), "SHALOM_SESSION=main", "ASK_SHALOM_TMUX_SOCKET="+tm.Socket)
				out, err := cmd.CombinedOutput()
				return string(out), err
			}
			if out, err := pane("--page", "none.html"); err == nil {
				t.Errorf("a file that isn't there: %s", out)
			}
			file := filepath.Join(dir, "my 100% #S report.html")
			write := func(text string) {
				if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			// until waits for a page whose version isn't old
			until := func(old string) string {
				t.Helper()
				for range 60 {
					x, err := s.Get(ctx, "main")
					if err == nil && x.Page != nil && x.Page.Path == file && x.Page.Version != old {
						return x.Page.Version
					}
					time.Sleep(100 * time.Millisecond)
				}
				t.Fatalf("no page newer than %q", old)
				return ""
			}
			write("one")
			if out, err := pane("--page", filepath.Base(file)); err != nil {
				t.Fatal(out, err)
			}
			first := until("")
			write("two")
			second := until(first)
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if v := until(second); v != "" {
				t.Errorf("gone, but version %q", v)
			}
			if out, err := pane("Still here", "40"); err != nil {
				t.Error(out, err)
			}
			if out, _ := pane(); !strings.Contains(out, "page: "+file) || !strings.Contains(out, "Still here") {
				t.Errorf("%s", out)
			}
			if out, err := pane("--page", ""); err != nil {
				t.Error(out, err)
			}
			if x, err := s.Get(ctx, "main"); err != nil || x.Page != nil || x.Note != "Still here" {
				t.Errorf("%+v %v", x, err)
			}
		})
	}
}
