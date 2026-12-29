package tools

import (
	"context"
	"strings"
	"testing"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
)

type oneTarget struct {
	target.Target
	a    v1.Agent
	list []session.Session
	sent []string
}

func (t *oneTarget) ListAgents(context.Context, string) ([]v1.Agent, error) {
	return []v1.Agent{t.a}, nil
}
func (t *oneTarget) DefaultSize() v1.Size { return v1.Size{} }
func (t *oneTarget) Sessions(context.Context, target.AgentRef) (target.SessionClient, error) {
	return &oneClient{t: t}, nil
}

type oneClient struct {
	target.SessionClient
	t *oneTarget
}

func (c *oneClient) List(context.Context) ([]session.Session, error) { return c.t.list, nil }
func (c *oneClient) Workspaces(context.Context) ([]session.Workspace, error) {
	return []session.Workspace{{Name: session.DefaultWorkspace}}, nil
}
func (c *oneClient) Close() error { return nil }
func (c *oneClient) Send(_ context.Context, _, text string) error {
	c.t.sent = append(c.t.sent, text)
	return nil
}

func TestSignedOut(t *testing.T) {
	one := &oneTarget{a: v1.Agent{Metadata: v1.ObjectMeta{Name: "coder", Namespace: "x"}, Spec: v1.AgentSpec{Program: v1.ProgramSpec{Kind: "claude"}}},
		list: []session.Session{{Name: "main", State: "needs-you", Ask: "sign in: this agent is not signed in"}}}
	open := func() *Set {
		s := New([]target.Ref{{Name: "t"}})
		s.Open = func(context.Context, target.Ref) (target.Target, error) { return one, nil }
		return s
	}
	ctx, args := t.Context(), map[string]any{"agent": "coder", "session": "main", "text": "fix it"}
	s := open()
	if r := s.AgentRows(ctx); !strings.Contains(r[0].Problem, "Claude Code") { // known from what the session asks
		t.Fatalf("%+v", r)
	}
	if r, err := s.sendToSession(ctx, args); err != nil || !strings.HasPrefix(r, "Not sent.") || len(one.sent) > 0 {
		t.Fatal(r, err, one.sent)
	}
	one.list[0].State, one.list[0].Ask = "idle", ""
	s = open()
	if r := s.AgentRows(ctx); r[0].Problem != "" {
		t.Fatalf("%+v", r)
	}
	if r, err := s.sendToSession(ctx, args); err != nil || len(one.sent) != 1 {
		t.Fatal(r, err)
	}
	one.a.Status.Login, one.list = &v1.LoginStatus{State: "missing"}, nil // no session yet
	if r := open().AgentRows(ctx); r[0].Problem == "" {
		t.Fatalf("%+v", r)
	}
}
