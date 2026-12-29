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

// TestRouting asks a real model (ROUTE_MODEL=claude:haiku) where 18 spoken requests should go, one after
// another, and counts the right ones. It only decides; nothing is sent anywhere.
func TestRouting(t *testing.T) {
	name := os.Getenv("ROUTE_MODEL")
	if name == "" {
		t.Skip("ROUTE_MODEL is not set")
	}
	m, done, err := models.New(name)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	r := New(m, tools.New(nil), nil)
	r.Warm()
	time.Sleep(3 * time.Second) // as when the app has just opened
	const note = `
Agents now. Pass the agent id exactly as shown.
- agent id "home/agents/coder": Writes and fixes the code of our app. Program claude. Sessions: login (running, "Fix the sign-in page"); panes (ready, "Split view for panes")
- agent id "home/agents/reviewer": Reviews changes and runs the tests. Program grok. Sessions: main (ready, "Review of the login fix")
- agent id "home/agents/docs": Writes documentation and guides. Program claude. Sessions: main (ready)
- agent id "work/agents/ops": Looks after our clusters and deployments. Program claude. Sessions: main (needs-you, "Clean up old pods")
Current session: agent id "home/agents/coder", session "panes". Unless the user names another agent or session, they mean this one.
`
	right := 0
	var took []time.Duration
	cases := [][]string{ // the words; the tool or reply; the agent; the session
		{"Ask the reviewer to run the tests again.", "send_to_session", "reviewer", "main"},
		{"Do it again, but smaller.", "send_to_session", "coder", "panes"},
		{"What is everyone doing?", "read_panes"},
		{"Tell ops yes, go ahead.", "answer", "ops"},
		{"Ask docs to write a page that explains how sign-in works.", "send_to_session", "docs", "main"},
		{"Why is the reviewer done?", "session_status", "reviewer"},
		{"Resize this pain, please.", "send_to_session", "coder", "panes"}, // misheard
		{"Do you remember what we talked about?", "reply"},
		{"Show me the report the reviewer made.", "show_file", "reviewer"},
		{"Stop the reviewer's session.", "stop_session", "reviewer"},
		{"Start a new session with docs to write the release notes.", "start_session", "docs"},
		{"The login page is still broken, tell the login session.", "send_to_session", "coder", "login"},
		{"Tell ops no, don't delete those pods.", "answer", "ops"},
		{"Give ops four gigabytes of memory.", "resize_agent", "ops"},
		{"Make the buttons bigger.", "send_to_session", "coder", "panes"},
		{"Ask ops which cluster staging runs on.", "send_to_session", "ops", "main"},
		{"Bring up the login pane.", "show_pane", "coder", "login"},
		{"You should stick to the last session.", "reply"},
	}
	for _, c := range cases {
		msgs := []shalom.Message{{Role: "system", Content: systemPrompt},
			{Role: "user", Content: "Ask the coder to put two panes side by side in the panes session"}, {Role: "assistant", Content: "Sent to coder, session panes."},
			{Role: "system", Content: note}, {Role: "user", Content: fmt.Sprintf(looking, "home/agents/coder", "panes", c[0])}}
		at := time.Now()
		a, err := m.Chat(t.Context(), msgs, r.schema())
		took = append(took, time.Since(at))
		got := []string{"reply"}
		if len(a.ToolCalls) > 0 {
			arg := func(k string) string { s, _ := a.ToolCalls[0].Arguments[k].(string); return s }
			id := arg("agent")
			got = []string{a.ToolCalls[0].Name, id[strings.LastIndex(id, "/")+1:], arg("session")}
			if got[2] == "" {
				got[2] = "main"
			}
		}
		if want := c[1:]; err == nil && len(got) >= len(want) && slices.Equal(got[:len(want)], want) {
			right++
		} else {
			t.Logf("%q: %v %q %v", c[0], got, a.Content, err)
		}
	}
	first := took[0]
	slices.Sort(took)
	t.Logf("%s: %d of %d right; first %v, median %v, slowest %v", name, right, len(cases), first.Round(10*time.Millisecond), took[len(took)/2].Round(10*time.Millisecond), took[len(took)-1].Round(10*time.Millisecond))
	if right < len(cases)-1 {
		t.Fail()
	}
}
