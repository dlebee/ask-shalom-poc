// Package local is this computer as a target. It has an agent for each program the owner uses on it, and the agent's
// sessions are the owner's own in that program (package claude, for one).
package local

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
	"github.com/dlebee/ask-shalom-poc/target/local/acpagent"
	"github.com/dlebee/ask-shalom-poc/target/local/claude"
	"github.com/dlebee/ask-shalom-poc/target/local/codex"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

const (
	Platform = "local"
	// Name is what this computer is called unless its Ref says otherwise, and so is Claude's agent on it.
	Name = "this-mac"
	// Namespace is only there because every agent has one.
	Namespace = "local"
)

func init() { target.Register(Platform, Open) }

// Program is one the owner has sessions in on this computer.
type Program interface {
	Kind() string // as in v1.ProgramSpec
	Role() string // for Shalom
	Sessions() target.SessionClient
	// WritePicture saves a picture where a session of it can read it, and says where that is.
	WritePicture(name string, data []byte) (string, error)
}

// programs are the ones there can be. Agent is what its agent is called; empty: as the computer. Missing says why it can't be
// added on this computer, if so; it may be left out.
var programs = []struct {
	kind, agent string
	open        func() Program
	missing     func() error
}{
	{kind: "claude", open: func() Program { return claude.New() }},
	{kind: codex.Kind, agent: "chatgpt", open: func() Program { return codex.New() }, missing: codex.Missing},
	{kind: acpagent.KindCursor, agent: "cursor", open: func() Program { return acpagent.Cursor() }, missing: func() error { return acpagent.Cursor().Missing() }},
	{kind: acpagent.KindGrok, agent: "grok-build", open: func() Program { return acpagent.Grok() }, missing: func() error { return acpagent.Grok().Missing() }},
	{kind: acpagent.KindOpenCode, agent: "opencode", open: func() Program { return acpagent.OpenCode() }, missing: func() error { return acpagent.OpenCode().Missing() }},
}

// Ref is this computer, as settings keep it. Its Context has the kinds of the programs to show, with commas between; empty is
// Claude alone.
func Ref() target.Ref { return target.Ref{Name: Name, Platform: Platform} }

// Shown are the kinds of the programs that ref shows.
func Shown(ref target.Ref) []string {
	if ref.Context == "" {
		return []string{"claude"}
	}
	return strings.Split(ref.Context, ",")
}

// Missing says why the programs of that kind can't be added on this computer, if so.
func Missing(kind string) error {
	for _, p := range programs {
		if p.kind == kind && p.missing != nil {
			return p.missing()
		}
	}
	return nil
}

// With is ref with the programs of that kind shown too, or not.
func With(ref target.Ref, kind string, shown bool) (target.Ref, error) {
	var kinds []string
	known := false
	for _, p := range programs { // in this order, however they were added
		has := slices.Contains(Shown(ref), p.kind)
		if p.kind == kind {
			known, has = true, shown
		}
		if has {
			kinds = append(kinds, p.kind)
		}
	}
	if !known || len(kinds) == 0 {
		return ref, errors.New("there is no program " + kind + " to show or hide here")
	}
	if ref.Context = strings.Join(kinds, ","); ref.Context == "claude" {
		ref.Context = ""
	}
	return ref, nil
}

type agent struct {
	name string
	Program
}

type Target struct {
	ref    target.Ref
	agents []agent
}

func Open(_ context.Context, ref target.Ref) (target.Target, error) {
	t := &Target{ref: ref}
	for _, kind := range Shown(ref) {
		for _, p := range programs {
			if p.kind != kind {
				continue
			}
			a := agent{name: p.agent, Program: p.open()}
			if a.name == "" {
				a.name = t.name()
			}
			t.agents = append(t.agents, a)
		}
	}
	t.meet()
	return t, nil
}

// meet has Cursor and Grok Build offer the folders of the others to start in, and one conversation shown once.
func (t *Target) meet() {
	var cursor *acpagent.Program
	for _, a := range t.agents {
		p, ok := a.Program.(*acpagent.Program)
		if !ok {
			continue
		}
		p.Near(t.folders)
		if p.Kind() == acpagent.KindCursor {
			cursor = p
		} else if cursor != nil {
			p.Without(cursor)
		}
	}
}

// folders are those that Claude and ChatGPT work in.
func (t *Target) folders(ctx context.Context) (out []session.Workspace) {
	for _, a := range t.agents {
		if _, ok := a.Program.(*acpagent.Program); !ok {
			l, _ := a.Sessions().Workspaces(ctx)
			out = append(out, l...)
		}
	}
	return out
}

func (t *Target) Ref() target.Ref { return t.ref }

func (t *Target) name() string {
	if t.ref.Name == "" {
		return Name
	}
	return t.ref.Name
}

// Health is good as long as one program answers: the others' agents say what is wrong with them.
func (t *Target) Health(ctx context.Context) (target.Health, error) {
	err := errors.New("no program of this computer is shown")
	for _, a := range t.agents {
		if _, err = a.Sessions().List(ctx); err == nil {
			return target.Health{Reachable: true, DefinitionInstalled: true, ControllerState: "healthy", Message: "nothing to install"}, nil
		}
	}
	return target.Health{}, err
}

func (t *Target) InstallDefinition(context.Context) error { return nil } // there is nothing to install

func (t *Target) Hosts(context.Context) ([]target.Host, error) {
	return []target.Host{{Name: t.name(), CPUs: runtime.NumCPU()}}, nil
}

func (t *Target) view(ctx context.Context, p agent) (v1.Agent, error) {
	a := v1.Agent{
		APIVersion: v1.APIVersion, Kind: v1.Kind,
		Metadata: v1.ObjectMeta{Name: p.name, Namespace: Namespace, Annotations: map[string]string{"askshalom.ai/role": p.Role()}},
		Spec:     v1.AgentSpec{Program: v1.ProgramSpec{Kind: p.Kind()}},
		Status:   v1.AgentStatus{Phase: v1.PhaseReady, Host: t.name()},
	}
	list, err := p.Sessions().List(ctx)
	for _, s := range list {
		a.Status.Sessions = append(a.Status.Sessions, v1.SessionBrief{Name: s.Name, State: v1.SessionState(s.State)})
	}
	return a, err
}

// ListAgents fails only when no program answers.
func (t *Target) ListAgents(ctx context.Context, namespace string) ([]v1.Agent, error) {
	if namespace != "" && namespace != Namespace {
		return nil, nil
	}
	out, errs := make([]v1.Agent, len(t.agents)), make([]error, len(t.agents))
	var wg sync.WaitGroup
	for i, a := range t.agents {
		wg.Go(func() { out[i], errs[i] = t.view(ctx, a) })
	}
	wg.Wait()
	for _, err := range errs {
		if err == nil {
			return out, nil
		}
	}
	return nil, errors.Join(errs...)
}

func (t *Target) agent(ref target.AgentRef) (agent, error) {
	var names []string
	for _, a := range t.agents {
		if ref.Name == a.name && (ref.Namespace == "" || ref.Namespace == Namespace) {
			return a, nil
		}
		names = append(names, Namespace+"/"+a.name)
	}
	return agent{}, errors.New("no agent " + ref.Namespace + "/" + ref.Name + " here: this computer has " + strings.Join(names, ", "))
}

func (t *Target) GetAgent(ctx context.Context, ref target.AgentRef) (v1.Agent, error) {
	a, err := t.agent(ref)
	if err != nil {
		return v1.Agent{}, err
	}
	return t.view(ctx, a)
}

func (t *Target) CreateAgent(context.Context, v1.Agent) (v1.Agent, error) {
	return v1.Agent{}, here.OnlyOwn("an agent can't be created here")
}

func (t *Target) DeleteAgent(context.Context, target.AgentRef) error {
	return here.OnlyOwn("it can't be deleted. To stop showing it, remove it in Settings, Targets")
}

func (t *Target) DefaultSize() v1.Size { return v1.Size{} }

func (t *Target) Resize(context.Context, target.AgentRef, v1.Size) error {
	return here.OnlyOwn("it has no size to change")
}

func (t *Target) SetLogin(context.Context, target.AgentRef, string, []byte) error {
	return here.OnlyOwn("there is nothing to sign in to; its program has its own sign-in")
}

func (t *Target) ReadFile(context.Context, target.AgentRef, string, int) ([]byte, error) {
	return nil, errors.New("a file of this computer is opened from the session that mentions it")
}

// WritePicture implements target.Writer.
func (t *Target) WritePicture(_ context.Context, ref target.AgentRef, name string, data []byte) (string, error) {
	a, err := t.agent(ref)
	if err != nil {
		return "", err
	}
	return a.WritePicture(name, data)
}

func (t *Target) Sessions(_ context.Context, ref target.AgentRef) (target.SessionClient, error) {
	a, err := t.agent(ref)
	if err != nil {
		return nil, err
	}
	return a.Sessions(), nil
}
