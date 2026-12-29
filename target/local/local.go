// Package local is this computer as a target: its one agent is the computer itself, and the agent's
// sessions are the Claude sessions the owner already has open, in Claude Desktop or a terminal. It only
// looks at them: nothing is installed, created or closed.
//
// The sessions are the owner's own. Listing them reads names, folders and states; a conversation is read
// only when Chat is called for that one session, and is never written down or logged.
package local

import (
	"context"
	"errors"
	"runtime"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
)

const (
	Platform = "local"
	// Name is what this computer is called unless its Ref says otherwise.
	Name = "this-mac"
	// Namespace is only there because every agent has one.
	Namespace = "local"

	role = "This computer. Its sessions are the user's own Claude sessions, opened by the user; each works in one folder (workspace)."
)

func init() { target.Register(Platform, Open) }

// Ref is this computer, as settings keep it.
func Ref() target.Ref { return target.Ref{Name: Name, Platform: Platform} }

type Target struct {
	ref target.Ref
	c   *claude
}

func Open(_ context.Context, ref target.Ref) (target.Target, error) {
	return &Target{ref: ref, c: newClaude()}, nil
}

func (t *Target) Ref() target.Ref { return t.ref }

func (t *Target) name() string {
	if t.ref.Name == "" {
		return Name
	}
	return t.ref.Name
}

func (t *Target) Health(ctx context.Context) (target.Health, error) {
	if _, err := t.c.list(ctx); err != nil {
		return target.Health{}, err
	}
	return target.Health{Reachable: true, DefinitionInstalled: true, ControllerState: "healthy", Message: "nothing to install"}, nil
}

// onlyOwn says why something can't be done to the owner's own computer.
func onlyOwn(what string) error {
	return errors.New(what + ": this is your own computer, and Ask Shalom only uses the sessions you have open on it")
}

func (t *Target) InstallDefinition(context.Context) error { return nil } // there is nothing to install

func (t *Target) Hosts(context.Context) ([]target.Host, error) {
	return []target.Host{{Name: t.name(), CPUs: runtime.NumCPU()}}, nil
}

func (t *Target) agent(rows []row) v1.Agent {
	a := v1.Agent{
		APIVersion: v1.APIVersion, Kind: v1.Kind,
		Metadata: v1.ObjectMeta{Name: t.name(), Namespace: Namespace, Annotations: map[string]string{"askshalom.ai/role": role}},
		Spec:     v1.AgentSpec{Program: v1.ProgramSpec{Kind: "claude"}},
		Status:   v1.AgentStatus{Phase: v1.PhaseReady, Host: t.name()},
	}
	for _, r := range rows {
		a.Status.Sessions = append(a.Status.Sessions, v1.SessionBrief{Name: r.Name, State: v1.SessionState(r.State)})
	}
	return a
}

func (t *Target) ListAgents(ctx context.Context, namespace string) ([]v1.Agent, error) {
	if namespace != "" && namespace != Namespace {
		return nil, nil
	}
	rows, err := t.c.list(ctx)
	if err != nil {
		return nil, err
	}
	return []v1.Agent{t.agent(rows)}, nil
}

func (t *Target) known(ref target.AgentRef) error {
	if ref.Name != t.name() || ref.Namespace != "" && ref.Namespace != Namespace {
		return errors.New("no agent " + ref.Namespace + "/" + ref.Name + " here: this computer is " + Namespace + "/" + t.name())
	}
	return nil
}

func (t *Target) GetAgent(ctx context.Context, ref target.AgentRef) (v1.Agent, error) {
	if err := t.known(ref); err != nil {
		return v1.Agent{}, err
	}
	rows, err := t.c.list(ctx)
	return t.agent(rows), err
}

func (t *Target) CreateAgent(context.Context, v1.Agent) (v1.Agent, error) {
	return v1.Agent{}, onlyOwn("an agent can't be created here")
}

func (t *Target) DeleteAgent(context.Context, target.AgentRef) error {
	return onlyOwn("it can't be deleted. To stop showing it, remove it in Settings, Targets")
}

func (t *Target) DefaultSize() v1.Size { return v1.Size{} }

func (t *Target) Resize(context.Context, target.AgentRef, v1.Size) error {
	return onlyOwn("it has no size to change")
}

func (t *Target) SetLogin(context.Context, target.AgentRef, string, []byte) error {
	return onlyOwn("there is nothing to sign in to; Claude has its own sign-in")
}

func (t *Target) ReadFile(context.Context, target.AgentRef, string, int) ([]byte, error) {
	return nil, errors.New("Ask Shalom doesn't open files of this computer; open it in Finder or in Claude")
}

func (t *Target) Sessions(_ context.Context, ref target.AgentRef) (target.SessionClient, error) {
	if err := t.known(ref); err != nil {
		return nil, err
	}
	return &client{c: t.c}, nil
}

type client struct{ c *claude }

func (c *client) Close() error { return nil }

func (c *client) List(ctx context.Context) ([]session.Session, error) {
	rows, err := c.c.list(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]session.Session, len(rows))
	for i, r := range rows {
		out[i] = r.Session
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
			out = append(out, session.Workspace{Name: r.Workspace, Path: r.dir, Repo: origin(r.dir)})
		}
	}
	return out, nil
}

func (c *client) AddWorkspace(context.Context, session.WorkspaceRequest) (session.Workspace, error) {
	return session.Workspace{}, onlyOwn("a folder can't be added from here. Open a session in it in Claude and it shows up by itself")
}

func (c *client) Start(context.Context, session.StartRequest) (session.Session, error) {
	return session.Session{}, onlyOwn("a session can't be started from here. Start it in Claude and it shows up by itself")
}

func (c *client) Stop(context.Context, string) error {
	return onlyOwn("it can't be stopped from here. Close it in Claude")
}

func (c *client) Answer(context.Context, string, bool) error {
	return errors.New("approve or decline it in Claude itself: Ask Shalom can't answer for you on this computer")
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

func (c *client) Models(context.Context) ([]session.Model, error) { return nil, nil }

func (c *client) SetModel(context.Context, string, session.ModelPick) error {
	return errors.New("change this session's model in Claude")
}
