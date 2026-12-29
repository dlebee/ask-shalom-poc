package router

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/models"
	"github.com/dlebee/ask-shalom-poc/shalom/tools"
)

// TestInWorkspace asks a real model for sessions in workspaces. Only ops has kevaso; coder and docs both
// have shop.
func TestInWorkspace(t *testing.T) {
	name := os.Getenv("ROUTE_MODEL")
	if name == "" {
		t.Skip("ROUTE_MODEL is not set")
	}
	with := note
	for id, ws := range map[string]string{"home/agents/coder": "shop, website", "home/agents/docs": "shop", "work/agents/ops": "kevaso"} {
		at := strings.Index(with, "- agent id \""+id)
		end := at + strings.Index(with[at:], "\n") + 1
		with = with[:end] + fmt.Sprintf("  Workspaces of %q: %s\n", id, ws) + with[end:]
	}
	for _, c := range [][]string{ // the words; then any of: tool agent workspace, "" for left out
		{"Start a session in kevaso on ops.", "start_session ops kevaso"},
		{"Start a session in kevaso.", "start_session  kevaso", "start_session ops kevaso"},
		{"Open a new session in the website project and have it fix the footer.", "start_session  website", "start_session coder website"},
		// The tool says it is on two agents, when the model doesn't ask itself.
		{"Start a session in shop.", "reply", "start_session  shop"},
		{"Start a session in shop on docs to write the release notes.", "start_session docs shop"},
		{"Start a new session with the reviewer.", "start_session reviewer "},
		{"Add the repo https://github.com/example/billing to the reviewer.", "add_workspace reviewer "},
		{"Ask the reviewer to run the tests again.", "send_to_session reviewer "},
		{"Which workspaces does the coder have?", "reply", "list_agents  "},
	} {
		t.Run(c[0], func(t *testing.T) {
			t.Parallel()
			m, done, err := models.New(name)
			if err != nil {
				t.Fatal(err)
			}
			defer done()
			a, err := m.Chat(t.Context(), []shalom.Message{{Role: "system", Content: systemPrompt}, {Role: "system", Content: with},
				{Role: "user", Content: fmt.Sprintf(looking, "home/agents/coder", "panes", c[0])}}, New(m, tools.New(nil), nil).schema())
			if err != nil {
				t.Fatal(err)
			}
			got := "reply"
			if len(a.ToolCalls) > 0 {
				arg := func(k string) string { s, _ := a.ToolCalls[0].Arguments[k].(string); return s }
				id := arg("agent")
				got = a.ToolCalls[0].Name + " " + id[strings.LastIndex(id, "/")+1:] + " " + arg("workspace")
			}
			if !slices.Contains(c[1:], got) {
				t.Errorf("%q %q", got, a.Content)
			}
		})
	}
}
