package service

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/program/claude"
	"github.com/dlebee/ask-shalom-poc/session"
)

// echoer is a program that says how it was started and then waits for input.
type echoer struct {
	claude.Program
	resumable bool
}

func (echoer) Validate(v1.ProgramSpec) error { return nil }
func (echoer) SessionCommand(_ v1.ProgramSpec, _, id, _ string) []string {
	return []string{"sh", "-c", "echo NEW $0; cat", id}
}
func (echoer) ResumeCommand(_ v1.ProgramSpec, _, id, prompt string) []string {
	return []string{"sh", "-c", `echo RESUMED "$0" WITH "$1"; cat`, id, prompt}
}
func (p echoer) Resumable(string) []string {
	if p.resumable {
		return []string{"true"}
	}
	return []string{"false"}
}
func (echoer) State(screen []string) (v1.SessionState, string) {
	if strings.Contains(strings.Join(screen, "\n"), "WORKING") {
		return v1.SessionRunning, ""
	}
	return v1.SessionIdle, ""
}

// A session started before an update is started again, with its conversation, at the next message.
func TestToldAgain(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("no tmux here")
	}
	for _, c := range []struct {
		name, first, say string
		told, resumable  bool
		again            bool
	}{
		{"old", "", "hello", false, true, true},
		{"up-to-date", "", "hello", true, true, false},
		{"command", "", "/clear", false, true, false},
		{"nothing-to-resume", "", "hello", false, false, false},
		{"busy", "WORKING", "hello", false, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			tm := Tmux{Socket: filepath.Join(dir, "s")}
			s, err := New(Config{Program: echoer{resumable: c.resumable}, Tmux: tm, OwnServer: true, Workdir: dir, Poll: 200 * time.Millisecond, Panes: &Served{}})
			if err != nil {
				t.Fatal(err)
			}
			defer exec.Command("tmux", "-S", tm.Socket, "kill-server").Run()
			go s.Run(ctx)
			for i := 0; ; i++ {
				if _, err = s.Start(ctx, session.StartRequest{Name: "main"}); err == nil {
					break
				}
				if i == 20 {
					t.Fatal(err)
				}
				time.Sleep(200 * time.Millisecond)
			}
			time.Sleep(time.Second)
			if c.first != "" {
				if err := tm.SendText(ctx, "main", c.first); err != nil {
					t.Fatal(err)
				}
			}
			if !c.told {
				if _, err := tm.run(ctx, "set-option", "-u", "-t", "=main:", "@ask_shalom_told"); err != nil {
					t.Fatal(err)
				}
			}
			time.Sleep(4 * time.Second)
			if err := s.Send(ctx, "main", c.say); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second)
			screen, _ := tm.Capture(ctx, "main", 100)
			text := strings.Join(screen, "\n")
			if got := strings.Contains(text, "RESUMED"); got != c.again || !strings.Contains(text, c.say) {
				t.Errorf("started again: %v, want %v\n%s", got, c.again, text)
			}
			ts, _ := tm.List(ctx)
			if c.again && (len(ts) != 1 || ts[0].Told != program.BriefingID()) {
				t.Errorf("%+v", ts)
			}
		})
	}
}
