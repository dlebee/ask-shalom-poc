// Package fake is an in-memory target.Target, registered as platform "fake", so the client, the MCP
// server and Shalom can be built and tested without Kevaso or Kubernetes.
//
// It starts with three agents (builder and docs in namespace "team", infra in "ops") and a few
// sessions, one of them waiting for an answer. Sessions answer like a slow, obedient program: what
// you send shows on their screen, followed by a canned reply.
//
// If Ref.Config names a file, the state is loaded from and saved to it (JSON), so separate CLI runs
// see each other's changes. Empty Config: memory only, shared by every Open of the same name.
package fake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
)

const Platform = "fake"

func init() { target.Register(Platform, Open) }

var (
	mu        sync.Mutex
	instances = map[string]*Target{}
)

// Open returns the instance for ref.Name, creating it on first use.
func Open(_ context.Context, ref target.Ref) (target.Target, error) {
	mu.Lock()
	defer mu.Unlock()
	if t, ok := instances[ref.Name]; ok {
		return t, nil
	}
	t := &Target{ref: ref, st: seed()}
	if ref.Config != "" {
		if b, err := os.ReadFile(ref.Config); err == nil {
			var st state
			if err := json.Unmarshal(b, &st); err != nil {
				return nil, fmt.Errorf("fake target %s: %w", ref.Config, err)
			}
			t.st = &st
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	instances[ref.Name] = t
	return t, nil
}

// Forget drops the instance for name, so the next Open starts from the seed (or its file) again.
func Forget(name string) {
	mu.Lock()
	defer mu.Unlock()
	delete(instances, name)
}

// Latency, if set, is added to every call, to see how the client behaves with a slow platform.
var Latency time.Duration

type state struct {
	Agents []*agent `json:"agents"`
}

type agent struct {
	Agent    v1.Agent    `json:"agent"`
	Sessions []*fsession `json:"sessions"`
	Work     Workspaces  `json:"workspaces,omitempty"`
}

type fsession struct {
	session.Session
	Screen []string `json:"screen"`
}

type Target struct {
	ref target.Ref
	mu  sync.Mutex
	st  *state
}

func seed() *state {
	now := time.Now().Add(-time.Hour).Truncate(time.Second)
	mk := func(ns, name, prog, role string, sess ...*fsession) *agent {
		a := v1.Agent{
			APIVersion: v1.APIVersion, Kind: v1.Kind,
			Metadata: v1.ObjectMeta{Name: name, Namespace: ns, Annotations: map[string]string{"askshalom.ai/role": role}},
			Spec:     v1.AgentSpec{Program: v1.ProgramSpec{Kind: prog}},
			Status:   v1.AgentStatus{Phase: v1.PhaseReady, Host: "fake-host-1", Login: &v1.LoginStatus{State: "valid"}},
		}
		return &agent{Agent: a, Sessions: sess}
	}
	s := func(name, st, title string, screen ...string) *fsession {
		return &fsession{Session: session.Session{Name: name, State: st, Title: title, Started: now}, Screen: screen}
	}
	ask := s("deploy", string(v1.SessionNeedsYou), "Deploy release 2.3", "Applying manifests to production...",
		"Run `kubectl apply -f prod/` on cluster prod-us? (y/n)")
	ask.Ask = "Run `kubectl apply -f prod/` on cluster prod-us?"
	return &state{Agents: []*agent{
		mk("team", "builder", "claude", "Writes and changes code, runs tests, fixes bugs.",
			s("main", string(v1.SessionIdle), "Parser work", "> fix the parser tests", "All 42 parser tests pass.", "Waiting for input."),
			s("hotfix", string(v1.SessionRunning), "Login crash", "> fix the login crash", "Reproducing the crash in auth/login.go...")),
		mk("team", "docs", "grok", "Writes and edits documentation and READMEs.",
			s("main", string(v1.SessionIdle), "README", "> update the install section", "README.md updated.", "Waiting for input.")),
		mk("ops", "infra", "claude", "Deploys services, manages clusters and CI.", ask),
	}}
}

func (t *Target) save() {
	if t.ref.Config == "" {
		return
	}
	b, _ := json.MarshalIndent(t.st, "", "  ")
	_ = os.WriteFile(t.ref.Config, b, 0o600)
}

func wait(ctx context.Context) error {
	if Latency > 0 {
		select {
		case <-time.After(Latency):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return ctx.Err()
}

func (t *Target) Ref() target.Ref { return t.ref }

func (t *Target) Health(ctx context.Context) (target.Health, error) {
	if err := wait(ctx); err != nil {
		return target.Health{}, err
	}
	return target.Health{Reachable: true, DefinitionInstalled: true, ControllerState: "healthy", Version: "fake"}, nil
}

func (t *Target) InstallDefinition(ctx context.Context) error { return wait(ctx) }

func (t *Target) Hosts(ctx context.Context) ([]target.Host, error) {
	return []target.Host{{Name: "fake-host-1"}}, wait(ctx)
}

func (t *Target) find(ref target.AgentRef) (*agent, error) {
	for _, a := range t.st.Agents {
		if a.Agent.Metadata.Name == ref.Name && (ref.Namespace == "" || a.Agent.Metadata.Namespace == ref.Namespace) {
			return a, nil
		}
	}
	return nil, fmt.Errorf("agent %s/%s not found", ref.Namespace, ref.Name)
}

func (t *Target) withSessions(a *agent) v1.Agent {
	out := a.Agent
	out.Status.Sessions = nil
	for _, s := range a.Sessions {
		out.Status.Sessions = append(out.Status.Sessions, v1.SessionBrief{Name: s.Name, State: v1.SessionState(s.State)})
	}
	return out
}

func (t *Target) ListAgents(ctx context.Context, namespace string) ([]v1.Agent, error) {
	if err := wait(ctx); err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []v1.Agent
	for _, a := range t.st.Agents {
		if namespace == "" || a.Agent.Metadata.Namespace == namespace {
			out = append(out, t.withSessions(a))
		}
	}
	return out, nil
}

func (t *Target) GetAgent(ctx context.Context, ref target.AgentRef) (v1.Agent, error) {
	if err := wait(ctx); err != nil {
		return v1.Agent{}, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	a, err := t.find(ref)
	if err != nil {
		return v1.Agent{}, err
	}
	return t.withSessions(a), nil
}

func (t *Target) CreateAgent(ctx context.Context, a v1.Agent) (v1.Agent, error) {
	if err := wait(ctx); err != nil {
		return v1.Agent{}, err
	}
	if a.Metadata.Namespace == v1.SystemNamespace {
		return v1.Agent{}, fmt.Errorf("namespace %s is reserved for Ask Shalom itself", v1.SystemNamespace)
	}
	if a.Metadata.Name == "" || a.Spec.Program.Kind == "" {
		return v1.Agent{}, errors.New("agent needs a name and spec.program.kind")
	}
	if a.Metadata.Namespace == "" {
		a.Metadata.Namespace = v1.AgentsNamespace
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, err := t.find(target.AgentRef{Namespace: a.Metadata.Namespace, Name: a.Metadata.Name}); err == nil {
		return v1.Agent{}, fmt.Errorf("agent %s/%s already exists", a.Metadata.Namespace, a.Metadata.Name)
	}
	a.APIVersion, a.Kind = v1.APIVersion, v1.Kind
	a.Status = v1.AgentStatus{Phase: v1.PhaseReady, Host: "fake-host-1", Login: &v1.LoginStatus{State: "valid"}}
	n := &agent{Agent: a}
	if w := a.Spec.Workspace; w != nil {
		for _, r := range w.Repos {
			_, _ = n.Work.Add(session.WorkspaceRequest{Repo: r.URL, Branch: r.Branch})
		}
	}
	t.st.Agents = append(t.st.Agents, n)
	t.save()
	return a, nil
}

func (t *Target) ReadFile(context.Context, target.AgentRef, string, int) ([]byte, error) {
	return nil, target.ErrNoFile
}

func (t *Target) SetLogin(context.Context, target.AgentRef, string, []byte) error { return nil }

func (t *Target) DefaultSize() v1.Size { return v1.Size{CPU: "2", Memory: "4Gi", Disk: "20Gi"} }

func (t *Target) Resize(ctx context.Context, ref target.AgentRef, size v1.Size) error {
	if err := wait(ctx); err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	a, err := t.find(ref)
	if err != nil {
		return err
	}
	if err := a.Agent.Spec.SetSize(size); err != nil {
		return err
	}
	t.save()
	return nil
}

func (t *Target) DeleteAgent(ctx context.Context, ref target.AgentRef) error {
	if err := wait(ctx); err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, a := range t.st.Agents {
		if a.Agent.Metadata.Name == ref.Name && a.Agent.Metadata.Namespace == ref.Namespace {
			t.st.Agents = append(t.st.Agents[:i], t.st.Agents[i+1:]...)
			t.save()
			return nil
		}
	}
	return fmt.Errorf("agent %s/%s not found", ref.Namespace, ref.Name)
}

func (t *Target) Sessions(ctx context.Context, ref target.AgentRef) (target.SessionClient, error) {
	if err := wait(ctx); err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, err := t.find(ref); err != nil {
		return nil, err
	}
	return &client{t: t, ref: ref}, nil
}

type client struct {
	t   *Target
	ref target.AgentRef
}

func (c *client) agent() (*agent, error) { return c.t.find(c.ref) }

func (c *client) sess(name string) (*agent, *fsession, error) {
	a, err := c.agent()
	if err != nil {
		return nil, nil, err
	}
	for _, s := range a.Sessions {
		if s.Name == name {
			return a, s, nil
		}
	}
	names := make([]string, 0, len(a.Sessions))
	for _, s := range a.Sessions {
		names = append(names, s.Name)
	}
	return nil, nil, fmt.Errorf("agent %s has no session %q (sessions: %s)", c.ref.Name, name, strings.Join(names, ", "))
}

func (c *client) List(ctx context.Context) ([]session.Session, error) {
	if err := wait(ctx); err != nil {
		return nil, err
	}
	c.t.mu.Lock()
	defer c.t.mu.Unlock()
	a, err := c.agent()
	if err != nil {
		return nil, err
	}
	out := make([]session.Session, 0, len(a.Sessions))
	for _, s := range a.Sessions {
		out = append(out, s.Session)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (c *client) Start(ctx context.Context, req session.StartRequest) (session.Session, error) {
	if err := wait(ctx); err != nil {
		return session.Session{}, err
	}
	c.t.mu.Lock()
	defer c.t.mu.Unlock()
	a, err := c.agent()
	if err != nil {
		return session.Session{}, err
	}
	if req.Name == "" {
		req.Name = fmt.Sprintf("s%d", len(a.Sessions)+1)
	}
	for _, s := range a.Sessions {
		if s.Name == req.Name {
			return session.Session{}, fmt.Errorf("session %q already exists", req.Name)
		}
	}
	in, err := a.Work.Find(req.Workspace)
	if err != nil {
		return session.Session{}, err
	}
	s := &fsession{Session: session.Session{Name: req.Name, Workspace: in, State: string(v1.SessionIdle), Started: time.Now()}}
	if req.Prompt != "" {
		s.State, s.Title = string(v1.SessionRunning), req.Prompt
		s.Screen = append(s.Screen, "> "+req.Prompt, "Working on it...")
	} else {
		s.Screen = append(s.Screen, "Waiting for input.")
	}
	a.Sessions = append(a.Sessions, s)
	c.t.save()
	return s.Session, nil
}

func (c *client) Chat(ctx context.Context, name string) (session.Chat, error) {
	if err := wait(ctx); err != nil {
		return session.Chat{}, err
	}
	c.t.mu.Lock()
	defer c.t.mu.Unlock()
	_, s, err := c.sess(name)
	if err != nil {
		return session.Chat{}, err
	}
	return session.Chat{Available: true, Messages: Conversation(s.Screen)}, nil
}

func (c *client) Send(ctx context.Context, name, text string) error {
	if err := wait(ctx); err != nil {
		return err
	}
	c.t.mu.Lock()
	defer c.t.mu.Unlock()
	_, s, err := c.sess(name)
	if err != nil {
		return err
	}
	s.Screen = append(s.Screen, "> "+text, "Working on it...")
	s.State, s.Ask = string(v1.SessionRunning), ""
	c.t.save()
	return nil
}

func (c *client) Output(ctx context.Context, name string, lines int) (session.Output, error) {
	if err := wait(ctx); err != nil {
		return session.Output{}, err
	}
	c.t.mu.Lock()
	defer c.t.mu.Unlock()
	_, s, err := c.sess(name)
	if err != nil {
		return session.Output{}, err
	}
	l := s.Screen
	if lines > 0 && len(l) > lines {
		l = l[len(l)-lines:]
	}
	return session.Output{Lines: append([]string(nil), l...)}, nil
}

func (c *client) Answer(ctx context.Context, name string, approve bool) error {
	if err := wait(ctx); err != nil {
		return err
	}
	c.t.mu.Lock()
	defer c.t.mu.Unlock()
	_, s, err := c.sess(name)
	if err != nil {
		return err
	}
	if s.State != string(v1.SessionNeedsYou) {
		return fmt.Errorf("session %q is %s, not waiting for an answer", name, s.State)
	}
	if approve {
		s.Screen = append(s.Screen, "y", "Approved. Continuing...")
		s.State = string(v1.SessionRunning)
	} else {
		s.Screen = append(s.Screen, "n", "Declined. Waiting for input.")
		s.State = string(v1.SessionIdle)
	}
	s.Ask = ""
	c.t.save()
	return nil
}

func (c *client) Stop(ctx context.Context, name string) error {
	if err := wait(ctx); err != nil {
		return err
	}
	c.t.mu.Lock()
	defer c.t.mu.Unlock()
	a, s, err := c.sess(name)
	if err != nil {
		return err
	}
	for i, x := range a.Sessions {
		if x == s {
			a.Sessions = append(a.Sessions[:i], a.Sessions[i+1:]...)
			break
		}
	}
	c.t.save()
	return nil
}

func (c *client) Workspaces(ctx context.Context) ([]session.Workspace, error) {
	if err := wait(ctx); err != nil {
		return nil, err
	}
	c.t.mu.Lock()
	defer c.t.mu.Unlock()
	a, err := c.agent()
	if err != nil {
		return nil, err
	}
	return a.Work.List(), nil
}

func (c *client) AddWorkspace(ctx context.Context, req session.WorkspaceRequest) (session.Workspace, error) {
	if err := wait(ctx); err != nil {
		return session.Workspace{}, err
	}
	c.t.mu.Lock()
	defer c.t.mu.Unlock()
	a, err := c.agent()
	if err != nil {
		return session.Workspace{}, err
	}
	w, err := a.Work.Add(req)
	if err == nil {
		c.t.save()
	}
	return w, err
}

func (c *client) Models(context.Context) ([]session.Model, error) { return SampleModels, nil }

func (c *client) SetModel(context.Context, string, session.ModelPick) error { return nil }

// SampleModels is what a fake agent can run.
var SampleModels = []session.Model{
	{ID: "grok-4.7", Name: "Grok 4.7", Default: true, Windows: []session.Window{{Size: "256k"}, {Size: "500k", Costly: true}}, Efforts: []string{"low", "medium", "high", "xhigh"}},
	{ID: "composer-2.5", Name: "Composer 2.5"},
	{ID: "claude-opus-5-6", Name: "Claude Opus 5.6", Windows: []session.Window{{Size: "300k"}, {Size: "1m", Costly: true}}, Efforts: []string{"low", "medium", "high", "xhigh", "max"}},
}

func (c *client) Panes(ctx context.Context) ([]session.Pane, error) {
	ss, err := c.List(ctx)
	if err != nil {
		return nil, err
	}
	c.t.mu.Lock()
	defer c.t.mu.Unlock()
	out := make([]session.Pane, 0, len(ss))
	for _, s := range ss {
		_, fs, _ := c.sess(s.Name)
		msg := ""
		if fs != nil && len(fs.Screen) > 0 {
			msg = fs.Screen[len(fs.Screen)-1]
		}
		if s.Ask != "" {
			msg = s.Ask
		}
		out = append(out, session.Pane{Name: s.Name, State: s.State, Title: s.Title, Message: msg})
	}
	return out, nil
}

func (c *client) Close() error { return nil }

// Conversation makes a conversation from the lines of a fake session's screen: "> " is you, "$ "
// is a tool, the rest is the agent.
func Conversation(lines []string) []session.Message {
	out := []session.Message{}
	for _, l := range lines {
		m := session.Message{Role: session.RoleAgent, Text: l}
		if t, ok := strings.CutPrefix(l, "> "); ok {
			m = session.Message{Role: session.RoleYou, Text: t}
		} else if t, ok := strings.CutPrefix(l, "$ "); ok {
			m = session.Message{Role: session.RoleTool, Text: "Execute: " + t}
		}
		if n := len(out); n > 0 && m.Role == session.RoleAgent && out[n-1].Role == session.RoleAgent {
			out[n-1].Text += "\n" + l
			continue
		}
		out = append(out, m)
	}
	return Number(out)
}

// Number gives messages their ids, in order.
func Number(ms []session.Message) []session.Message {
	for i := range ms {
		ms[i].ID = fmt.Sprintf("m%d", i+1)
	}
	return ms
}
