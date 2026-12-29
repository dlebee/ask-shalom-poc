package backend_test

import (
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/session"
	basefake "github.com/dlebee/ask-shalom-poc/target/fake"
)

// The menu gets each agent's workspaces and which session is in which; a session can start in a new one.
func TestWorkspaces(t *testing.T) {
	was := basefake.CloneTime
	basefake.CloneTime = 0
	defer func() { basefake.CloneTime = was }()
	b, _, _ := setup(t)
	agent := func(name string) backend.AgentView {
		for _, a := range b.Agents() {
			if a.Name == name {
				return a
			}
		}
		t.Fatal("no " + name)
		return backend.AgentView{}
	}
	names := func(a backend.AgentView) string {
		var out []string
		for _, w := range a.Workspaces {
			out = append(out, w.Name)
		}
		return strings.Join(out, " ")
	}
	in := func(a backend.AgentView, name string) string {
		for _, s := range a.Sessions {
			if s.Name == name {
				return s.Workspace
			}
		}
		return "?"
	}
	a := agent("builder")
	if names(a) != "home shop docs-site" || in(a, "docs") != "docs-site" || in(a, "main") != "" {
		t.Fatalf("%s %+v", names(a), a.Sessions)
	}
	p := *ref(t, b, "builder", "")
	w, err := b.AddWorkspace(p, session.WorkspaceRequest{Repo: "https://github.com/example/billing"})
	if err != nil || w.Name != "billing" {
		t.Fatalf("%+v %v", w, err)
	}
	p.Session = "invoices"
	if _, err := b.StartSession(p, "", "billing", nil); err != nil {
		t.Fatal(err)
	}
	if a = agent("builder"); names(a) != "home shop docs-site billing" || in(a, "invoices") != "billing" {
		t.Errorf("%s %+v", names(a), a.Sessions)
	}
	p.Session = "x"
	if _, err := b.StartSession(p, "", "nowhere", nil); err == nil {
		t.Error("started in a workspace that isn't there")
	}
	for _, c := range b.Overview(p).Sessions {
		if c.Name == "invoices" && c.Workspace != "billing" {
			t.Errorf("%+v", c)
		}
	}
}
