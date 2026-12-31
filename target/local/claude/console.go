package claude

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom/cli"
)

// The console of a session is Claude Code itself, in a terminal inside the app, with all its / commands. Only one Claude
// Code at a time goes on with a conversation: the console opens when the session isn't at work, and ends when something
// is done with the session outside it.

// Console implements target.Consoler.
func (c *client) Console(ctx context.Context, name string, start func(dir, command string) (int, error)) (int, error) {
	c.c.fresh()
	r, err := c.c.find(ctx, name)
	if err != nil {
		return 0, err
	}
	bin, err := cli.Find("claude")
	if err != nil {
		return 0, errors.New("Claude Code isn't installed on this computer")
	}
	c.c.settle(r.id)
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	if pid := c.c.console(r.id); pid != 0 {
		return pid, nil
	}
	switch {
	case c.c.turns[r.id].atWork() && !c.c.turns[r.id].left, c.c.leftRunning(r.id, r.pid):
		return 0, fmt.Errorf("%s is at work. Its console opens once it is done", r.Name)
	case !r.ours && r.State != session.Asleep:
		return 0, fmt.Errorf("%s is open somewhere else. Take it over first", r.Name)
	}
	if st, err := os.Stat(r.cwd); err != nil || !st.IsDir() {
		return 0, fmt.Errorf("the folder %s works in is gone", r.Name)
	}
	var rec record
	for _, x := range c.c.records() {
		if x.Claude == r.id {
			rec = x
		}
	}
	j := job{id: r.id, name: r.Name, model: r.model, effort: r.effort, mode: c.c.mode(r.id, rec.Mode), folders: rec.folders(), remote: c.c.remoteOf(r.id)}
	words := append([]string{"/usr/bin/env", "ASK_SHALOM_INSIDE=1", "ASK_SHALOM_SESSION=" + r.Name, bin}, j.consoleArgs()...)
	for i, w := range words {
		words[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
	}
	pid, err := start(r.cwd, "clear; exec "+strings.Join(words, " "))
	if err != nil {
		return 0, err
	}
	delete(c.c.turns, r.id)
	c.c.consoles[r.id], c.c.at = pid, time.Time{}
	return pid, nil
}

// console is the process of a session's console, 0 when it has none. c.mu is held.
func (c *claude) console(id string) int {
	pid := c.consoles[id]
	if pid != 0 && !c.alive(pid) {
		delete(c.consoles, id)
		return 0
	}
	return pid
}

func (c *claude) inConsole(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.console(id) != 0
}

func (c *claude) fresh() {
	c.mu.Lock()
	c.at = time.Time{}
	c.mu.Unlock()
}

// free ends the console of a session, so that it can go on outside it. One at work isn't interrupted.
func (c *claude) free(r *row) error {
	c.mu.Lock()
	pid := c.console(r.id)
	c.mu.Unlock()
	if pid == 0 {
		return nil
	}
	switch r.State {
	case string(v1.SessionRunning):
		return fmt.Errorf("%s is at work in its console. Write to it there, or wait until it is done", r.Name)
	case string(v1.SessionNeedsYou):
		return fmt.Errorf("%s is asking you something in its console. Answer it there first", r.Name)
	}
	if err := c.end(pid); err != nil {
		return fmt.Errorf("the console of %s didn't close: %w", r.Name, err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.consoles, r.id)
	r.State, r.pid, r.console, c.at = session.Asleep, 0, false, time.Time{}
	return nil
}

// fromTerminal takes a session out of a terminal window: Claude ends there, and what was said goes on here.
func (c *claude) fromTerminal(r row) error {
	if err := c.end(r.pid); err != nil {
		return fmt.Errorf("%s wasn't taken over: %w", r.Name, err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = time.Time{}
	all := c.forks()
	for i := range all {
		if all[i].Claude == r.id {
			all[i].ActiveAt = c.now().UnixMilli()
			return c.keepForks(all)
		}
	}
	model, effort, _ := strings.Cut(strings.TrimSuffix(r.Model, ")"), " (")
	return c.keepForks(append(all, record{ID: forkIDs + newID(), Claude: r.id, Title: r.Name, CWD: r.cwd, ActiveAt: c.now().UnixMilli(), Model: model, Effort: effort}))
}
