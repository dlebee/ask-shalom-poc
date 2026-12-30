// Package claude is Claude on this computer: the sessions the owner already has open, in Claude Desktop or a terminal,
// and those they had lately. It only looks at them: nothing is installed, created or closed.
//
// The sessions are the owner's own. Listing them reads names, folders and states; a conversation is read
// only when Chat is called for that one session, and is never written down or logged.
package claude

import (
	"context"
	"errors"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// Program is Claude as one of the programs of this computer (package local).
type Program struct{ c *claude }

func New() *Program { return &Program{newClaude()} }

func (p *Program) Kind() string { return "claude" }

func (p *Program) Role() string {
	return "This computer. Its sessions are the user's own Claude sessions, opened by the user; each works in one folder (workspace)."
}

func (p *Program) Sessions() target.SessionClient { return &client{c: p.c} }

type client struct{ c *claude }

func (c *client) Close() error { return nil }

func (c *client) List(ctx context.Context) ([]session.Session, error) {
	rows, err := c.c.list(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]session.Session, len(rows))
	panes := here.Panes(c.c.panesFile())
	for i, r := range rows {
		out[i] = r.Session
		panes[r.id].On(&out[i])
	}
	return out, nil
}

// Workspaces are the folders sessions are open in.
func (c *client) Workspaces(ctx context.Context) ([]session.Workspace, error) {
	rows, err := c.c.list(ctx)
	if err != nil {
		return nil, err
	}
	out, seen := []session.Workspace{}, map[string]bool{}
	for _, r := range rows {
		if !seen[r.dir] {
			seen[r.dir] = true
			out = append(out, session.Workspace{Name: r.Workspace, Path: r.dir, Repo: here.Origin(r.dir)})
		}
	}
	return out, nil
}

func (c *client) AddWorkspace(context.Context, session.WorkspaceRequest) (session.Workspace, error) {
	return session.Workspace{}, here.OnlyOwn("a folder can't be added from here. Open a session in it in Claude and it shows up by itself")
}

func (c *client) Start(context.Context, session.StartRequest) (session.Session, error) {
	return session.Session{}, here.OnlyOwn("a session can't be started from here. Start it in Claude and it shows up by itself")
}

func (c *client) Stop(context.Context, string) error {
	return here.OnlyOwn("it can't be stopped from here. Close it in Claude")
}

func (c *client) Answer(ctx context.Context, name string, approve bool) error {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	return c.c.answer(r, approve, "")
}

func (c *client) Output(context.Context, string, int) (session.Output, error) {
	return session.Output{}, errors.New("this session's screen is in Claude; here you can read its conversation")
}

func (c *client) Panes(ctx context.Context) ([]session.Pane, error) {
	rows, err := c.c.list(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]session.Pane, len(rows))
	for i, r := range rows {
		out[i] = session.Pane{Name: r.Name, State: r.State, Title: r.Name}
	}
	return out, nil
}
