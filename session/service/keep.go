package service

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/session"
)

// A session never ends by itself. The tmux server goes when the agent restarts, so whoever keeps it
// writes the sessions down on the agent's disk and starts them again, each on with its conversation.
// Only stopping a session forgets it.

type keptSession struct {
	Name    string    `json:"name"`
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Started time.Time `json:"started"`
	Pick    string    `json:"pick,omitempty"`
	Page    string    `json:"page,omitempty"`
	// Where it works; both empty for one started before there were workspaces.
	Workspace string `json:"workspace,omitempty"`
	Dir       string `json:"dir,omitempty"`
}

// keptMark says that this tmux server has the sessions of the one before it. Without it the list of
// sessions is not complete, and must not be written down.
const keptMark = "@ask_shalom_kept"

// KeepSessions keeps the tmux server up and its sessions through restarts, until ctx ends. ready is
// closed once the first server has them.
func KeepSessions(ctx context.Context, tm Tmux, prog program.Program, spec v1.ProgramSpec, workdir string, ready chan<- struct{}) {
	home, err := os.UserHomeDir()
	if err != nil {
		log.Printf("sessions: %v", err)
	}
	file := filepath.Join(home, session.SessionsFile)
	var last []keptSession
	for {
		if err := tm.EnsureServer(ctx); err != nil {
			log.Printf("tmux: %v", err)
		} else if tm.Mark(ctx, keptMark) == "" {
			restore(ctx, tm, prog, spec, workdir, file)
			if err := tm.SetMark(ctx, keptMark, "1"); err != nil {
				log.Printf("sessions: %v", err)
			}
		} else if ts, err := tm.List(ctx); err == nil && ctx.Err() == nil {
			// An empty answer also comes from a server that has just died: ask again before believing it.
			if len(ts) > 0 || tm.Mark(ctx, keptMark) != "" {
				now := []keptSession{}
				for _, t := range ts {
					now = append(now, keptSession{t.Name, t.ID, t.Title, t.Created, t.Pick, t.Page, t.Workspace, t.Dir})
				}
				if last == nil || !slices.Equal(now, last) {
					b, _ := json.MarshalIndent(now, "", "  ")
					if err := writePrivate(file, b); err != nil {
						log.Printf("sessions: %v", err)
					} else {
						last = now
					}
				}
			}
		}
		if ready != nil {
			close(ready)
			ready = nil
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func restore(ctx context.Context, tm Tmux, prog program.Program, spec v1.ProgramSpec, workdir, file string) {
	b, err := os.ReadFile(file)
	if err != nil {
		return // none yet
	}
	var ks []keptSession
	if err := json.Unmarshal(b, &ks); err != nil {
		log.Printf("sessions: %s: %v", file, err)
		return
	}
	run := func(ctx context.Context, argv []string) (int, string, error) { return runHere(ctx, workdir, argv) }
	if slices.ContainsFunc(ks, func(k keptSession) bool { return k.Pick != "" }) {
		g := &settingsGuard{file: prog.Settings(), copy: "ask-shalom-keeper", run: run}
		if err := g.hold(ctx); err != nil {
			log.Print(err)
		} else {
			defer g.releaseLater(ctx)
		}
	}
	for _, k := range ks {
		if !nameRE.MatchString(k.Name) || k.ID == "" {
			continue
		}
		t := tmuxSession{Name: k.Name, ID: k.ID, Title: k.Title, Created: k.Started, Pick: k.Pick, Page: page(k.Page), Workspace: k.Workspace, Dir: k.Dir}
		dir := workdir
		if st, err := os.Stat(k.Dir); err == nil && st.IsDir() {
			dir = k.Dir
		} else if k.Dir != "" {
			log.Printf("session %s: its folder %s is gone", k.Name, k.Dir)
		}
		if err := tm.New(ctx, t, dir, continueCommand(ctx, prog, picked(prog, spec, k.Pick), k.Name, k.ID, "", dir, run)); err != nil {
			log.Printf("session %s: not brought back: %v", k.Name, err)
			continue
		}
		log.Printf("session %s: brought back", k.Name)
	}
}

// continueCommand goes on with a session's conversation, or starts it if it has none yet; prompt may be
// empty.
func continueCommand(ctx context.Context, prog program.Program, spec v1.ProgramSpec, name, id, prompt, dir string, run func(context.Context, []string) (int, string, error)) string {
	cmd := prog.SessionCommand(spec, name, id, prompt)
	if argv := inFolder(dir, prog.Resumable(id)); argv != nil {
		if rc, _, err := run(ctx, argv); err == nil && rc == 0 {
			cmd = prog.ResumeCommand(spec, name, id, prompt)
		}
	}
	return withLogin(Quote(cmd))
}

// runHere runs argv in this container and returns its exit code and what it printed.
func runHere(ctx context.Context, dir string, argv []string) (int, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if _, ok := err.(*exec.ExitError); ok && ctx.Err() == nil {
		return cmd.ProcessState.ExitCode(), string(out), nil
	}
	return 0, string(out), err
}
