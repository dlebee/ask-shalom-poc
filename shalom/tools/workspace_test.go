package tools

import (
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/target"
	"github.com/dlebee/ask-shalom-poc/target/fake"
)

// The fake target has builder, docs and infra.
func TestWorkspaces(t *testing.T) {
	fake.CloneTime = 0
	fake.Forget("work-test")
	s := New([]target.Ref{{Name: "work-test", Platform: fake.Platform}})
	defer s.Close()
	do := func(tool string, args map[string]any) string {
		t.Helper()
		x, _ := s.Lookup(tool)
		out, err := x.Call(t.Context(), args)
		if err != nil {
			return "error: " + err.Error()
		}
		return out
	}
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"add_workspace", map[string]any{"agent": "builder", "repo": "https://example.com/x/kevaso-core.git"}, "Added workspace kevaso-core on builder."},
		{"add_workspace", map[string]any{"agent": "builder", "repo": "https://example.com/x/kevaso-core"}, "there already"},
		{"add_workspace", map[string]any{"agent": "builder", "repo": "https://example.com/x/missing"}, "could not be cloned: there is no public"},
		{"start_session", map[string]any{"agent": "builder", "workspace": "Kevaso core", "session": "a"}, "Started session a in builder, workspace kevaso-core"},
		{"start_session", map[string]any{"workspace": "kevaso core", "session": "b"}, "Started session b in builder, workspace kevaso-core"},
		{"start_session", map[string]any{"agent": "docs", "workspace": "kevaso-core"}, "docs has no workspace \"kevaso-core\" (it has home)"},
		{"start_session", map[string]any{"workspace": "shop"}, "no agent has a workspace"},
		{"start_session", map[string]any{"workspace": "home"}, "no agent has a workspace"},
		{"start_session", map[string]any{}, "say the agent"},
		{"add_workspace", map[string]any{"agent": "docs", "name": "Kevaso core"}, "Added workspace Kevaso-core on docs."},
		{"start_session", map[string]any{"workspace": "kevaso core"}, "builder and docs each have"},
		{"start_session", map[string]any{"agent": "docs", "session": "c"}, "Started session c in docs ("},
	} {
		if got := do(c.tool, c.args); !strings.Contains(got, c.want) {
			t.Errorf("%s %v: %s", c.tool, c.args, got)
		}
	}
	for _, r := range s.AgentRows(t.Context()) {
		if got := strings.Join(r.Workspaces, " ") + "|" + r.In["a"] + r.In["c"]; r.Name == "builder" && got != "kevaso-core missing (failed)|kevaso-core" || r.Name == "docs" && got != "Kevaso-core|" {
			t.Errorf("%s: %s", r.Name, got)
		}
	}
}
