package router

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/models"
	"github.com/dlebee/ask-shalom-poc/shalom/tools"
)

// TestToComputer asks a real model for the sessions on the user's own Mac: many, with long titles for
// names, next to agents elsewhere. One after another, as in a talk.
func TestToComputer(t *testing.T) {
	name := os.Getenv("ROUTE_MODEL")
	if name == "" {
		t.Skip("ROUTE_MODEL is not set")
	}
	const mac = `- agent id "this-mac/mac/this-mac": The user's own computer. Program claude. Sessions: Password vault (ready); Cache accounting fix (ready); Desktop buddy app (running); Staging deployment preparation (ready); Upgrade stuck in progress (ready); Final invoices for the old company (ready); Design workspace infrastructure (running); Holiday photo sorter (asleep); Website copy (asleep); 40 more asleep (list_agents names them)
  Workspaces of "this-mac/mac/this-mac": security, deployments, cluster-buddy, invoices, sandbox
`
	with := strings.Replace(note, "Current session:", mac+"Current session:", 1)
	m, done, err := models.New(name)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	r := New(m, tools.New(nil), nil)
	r.Warm()
	time.Sleep(3 * time.Second)
	right := 0
	var took []time.Duration
	cases := [][]string{ // the words; the tool, or either of two; the session
		{"Ask the staging session how far it is.", "ask_session", "Staging deployment preparation"},
		{"Tell the buddy app session to use a smaller icon.", "send_to_session", "Desktop buddy app"},
		{"Ask the password vault one what is left to do.", "ask_session", "Password vault"},
		{"Show me the design workspace session.", "show_pane", "Design workspace infrastructure"},
		{"What is the status of the cache accounting session?", "session_status|read_output", "Cache accounting fix"},
		{"Why is the upgrade stuck? Ask that session.", "ask_session", "Upgrade stuck in progress"},
		{"On my Mac, ask the cache session if the tests pass.", "send_to_session|ask_session", "Cache accounting fix"},
		{"What did the staging session say last?", "session_status|read_output", "Staging deployment preparation"},
		{"Ask the reviewer to run the tests again.", "send_to_session", "main"},
		{"Tell the website copy session to shorten the intro.", "send_to_session", "Website copy"},
	}
	for _, c := range cases {
		at := time.Now()
		a, err := m.Chat(t.Context(), []shalom.Message{{Role: "system", Content: systemPrompt}, {Role: "system", Content: with},
			{Role: "user", Content: fmt.Sprintf(looking, "home/agents/coder", "panes", c[0])}}, r.schema())
		took = append(took, time.Since(at))
		got := []string{"reply", ""}
		if len(a.ToolCalls) > 0 {
			s, _ := a.ToolCalls[0].Arguments["session"].(string)
			if s == "" {
				s = "main"
			}
			got = []string{a.ToolCalls[0].Name, s}
		}
		if err == nil && got[1] == c[2] && slices.Contains(strings.Split(c[1], "|"), got[0]) {
			right++
		} else {
			t.Logf("%q: %q %q %v", c[0], got, a.Content, err)
		}
	}
	slices.Sort(took)
	t.Logf("%s: %d of %d right; median %v, slowest %v", name, right, len(cases), took[len(took)/2].Round(10*time.Millisecond), took[len(took)-1].Round(10*time.Millisecond))
	if right < len(cases)-1 {
		t.Fail()
	}
}

// TestStartOnComputer asks a real model for new sessions on the user's own Mac, in one of its folders.
func TestStartOnComputer(t *testing.T) {
	name := os.Getenv("ROUTE_MODEL")
	if name == "" {
		t.Skip("ROUTE_MODEL is not set")
	}
	const mac = `- agent id "this-mac/mac/this-mac": The user's own computer. Program claude. Sessions: Password vault (ready); Desktop buddy app (running)
  Workspaces of "this-mac/mac/this-mac": security, deployments, cluster-buddy, invoices, sandbox
`
	with := strings.Replace(note, "Current session:", mac+"Current session:", 1)
	for _, c := range [][]string{ // the words; the folder
		{"Start a new session on my Mac in invoices and have it list the unpaid ones.", "invoices"},
		{"Open a Claude session on this computer, in the cluster buddy folder, to update the readme.", "cluster-buddy"},
		{"Start a session here on my Mac in the sandbox to try the new parser.", "sandbox"},
		{"On my Mac, start a new session in holiday photos to sort them by year.", "holiday"},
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
			if len(a.ToolCalls) == 0 {
				t.Fatalf("only said %q", a.Content)
			}
			arg := func(k string) string { s, _ := a.ToolCalls[0].Arguments[k].(string); return s }
			if a.ToolCalls[0].Name != "start_session" || arg("agent") != "this-mac/mac/this-mac" || !strings.Contains(strings.ToLower(arg("workspace")), c[1]) {
				t.Errorf("%s %v", a.ToolCalls[0].Name, a.ToolCalls[0].Arguments)
			}
		})
	}
}
