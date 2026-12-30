package claude

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// Start begins a session of Ask Shalom's own, with a record like that of a fork (fork.go). It doesn't ask for each command: Claude looks at them
// itself (asks.go), and the user can change that.
func (c *client) Start(ctx context.Context, req session.StartRequest) (session.Session, error) {
	none, text := session.Session{}, strings.TrimSpace(req.Prompt)
	if text == "" {
		return none, errors.New("say what it should do first: Claude keeps no session without a message")
	}
	all, err := c.Workspaces(ctx)
	if err != nil {
		return none, err
	}
	dir, err := here.Folder(req.Workspace, c.c.home, all)
	if err != nil {
		return none, err
	}
	var pick session.ModelPick
	if req.Pick != nil {
		pick = *req.Pick
		models, _ := c.Models(ctx)
		if !slices.ContainsFunc(models, func(m session.Model) bool { return m.ID == pick.Model }) {
			return none, fmt.Errorf("there is no model %q to pick here", pick.Model)
		}
		if strings.Contains(pick.Model, "haiku") {
			pick.Effort = "" // it has none
		} else if e := models[0].Efforts; pick.Effort != "" && !slices.Contains(e, pick.Effort) {
			return none, fmt.Errorf("effort is one of %s", strings.Join(e, ", "))
		}
	}
	rows, err := c.c.list(ctx)
	if err != nil {
		return none, err
	}
	name := here.NameFor(req.Name, text, func(n string) bool { return slices.ContainsFunc(rows, func(r row) bool { return r.Name == n }) })
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	n, had := newID(), c.c.forks()
	if err := c.c.keepForks(append(slices.Clone(had), record{ID: forkIDs + n, Claude: n, Title: name, CWD: dir, ActiveAt: c.c.now().UnixMilli(), Model: pick.Model, Effort: pick.Effort, Mode: session.AsksNever})); err != nil {
		return none, err
	}
	s := session.Session{Name: name, State: string(v1.SessionRunning), Started: c.c.now()}
	if err := c.c.launch(row{id: n, Session: s}, job{fork: n, name: name, dir: dir, model: pick.Model, effort: pick.Effort, text: text, mode: session.AsksNever}, nil); err != nil {
		_ = c.c.keepForks(had)
		return none, err
	}
	for _, w := range all {
		if w.Path == here.Project(dir, c.c.home) {
			s.Workspace = w.Name
		}
	}
	return s, nil
}

// Stop ends what Ask Shalom has a session do. The session stays.
func (c *client) Stop(ctx context.Context, name string) error {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	t := c.c.turns[r.id]
	if !t.atWork() || t.left {
		if r.State == session.Asleep || r.ours {
			return fmt.Errorf("%s isn't at work", r.Name)
		}
		return fmt.Errorf("%s is open in Claude: stop it there", r.Name)
	}
	t.halt, t.asks, c.c.at = true, nil, c.c.at.Add(-stale)
	t.run.stop()
	return nil
}
