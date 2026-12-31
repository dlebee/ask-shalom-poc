package router

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/models"
	"github.com/dlebee/ask-shalom-poc/shalom/tools"
	"github.com/dlebee/ask-shalom-poc/target"
)

// TestOwner asks a real model who has a session of the user's computer: it knows that from the list, and must not
// pass the question on to the session.
func TestOwner(t *testing.T) {
	name := os.Getenv("ROUTE_MODEL")
	if name == "" {
		t.Skip("ROUTE_MODEL is not set")
	}
	const mac = `- agent id "this-mac": The user's own computer. Program claude. Sessions: Password vault (ready, Claude Desktop has it); Takeover test (ready, Ask Shalom has it); Desktop buddy app (running, Claude Desktop has it); Website copy (asleep)
`
	with := strings.Replace(note, "Current session: agent id \"home/agents/coder\", session \"panes\"", mac+"Current session: agent id \"this-mac\", session \"Takeover test\" (Ask Shalom has it)", 1)
	for q, want := range map[string]string{
		"Who owns this session, you or Claude Desktop?":            `(?i)shalom|\bI (have|own|do)|\bme\b`,
		"Is the password vault session owned by Claude Desktop?":   `(?i)yes|claude desktop has`,
		"Who has the website copy session?":                        `(?i)nobody|no one|neither|not open|isn.t open`,
		"Which sessions do you own?":                               `(?i)takeover test`,
		"Tell this session to add a label that shows who owns it.": "send",
	} {
		t.Run(q, func(t *testing.T) {
			t.Parallel()
			m, done, err := models.New(name)
			if err != nil {
				t.Fatal(err)
			}
			defer done()
			a, err := m.Chat(t.Context(), []shalom.Message{{Role: "system", Content: systemPrompt}, {Role: "system", Content: with}, {Role: "user", Content: q}}, New(m, tools.New(nil), nil).schema())
			if err != nil {
				t.Fatal(err)
			}
			tool := ""
			if len(a.ToolCalls) > 0 {
				tool = a.ToolCalls[0].Name
			}
			t.Logf("%s %q", tool, a.Content)
			looks := tool == "session_status" || tool == "list_sessions" || tool == "list_agents" // these say it too
			if want == "send" && tool != "send_to_session" || want != "send" && !looks && (tool != "" || !regexp.MustCompile(want).MatchString(a.Content)) {
				t.Fail()
			}
		})
	}
}

// TestManage: owning, giving back and finishing are done, not said to the session.
func TestManage(t *testing.T) {
	name := os.Getenv("ROUTE_MODEL")
	if name == "" {
		t.Skip("ROUTE_MODEL is not set")
	}
	const mac = `- agent id "this-mac": The user's own computer. Program claude. Sessions: Password vault (ready, Claude Desktop has it); Takeover test (ready, Ask Shalom has it); Desktop buddy app (running, Claude Desktop has it); Website copy (asleep)
`
	with := strings.Replace(note, "Current session: agent id \"home/agents/coder\", session \"panes\"", mac+"Current session: agent id \"this-mac\", session \"Takeover test\" (Ask Shalom has it)", 1)
	for q, want := range map[string][2]string{
		"I want to take over all the sessions. I want to own all the sessions.": {"take_over", "all"},
		"Take over the password vault session":                                  {"take_over", "Password vault"},
		"Give this session back to Claude":                                      {"give_back", "Takeover test"},
		"I'm done with the password vault for now":                              {"done", "Password vault"},
		"Call this session Blue header":                                         {"rename", "Takeover test"},
		"Archive the website copy session":                                      {"archive", "Website copy"},
	} {
		t.Run(q, func(t *testing.T) {
			t.Parallel()
			m, done, err := models.New(name)
			if err != nil {
				t.Fatal(err)
			}
			defer done()
			set := tools.New(nil)
			set.Manage = func(context.Context, string, target.AgentRef, string, string, string) (string, error) { return "", nil }
			set.SetScreen = func(string) error { return nil }
			set.ShowApp = func(string, bool) (string, error) { return "", nil }
			set.SetVoice, set.Speakers = func(string, string) (string, error) { return "", nil }, []string{"heart", "michael", "fenrir"}
			a, err := m.Chat(t.Context(), []shalom.Message{{Role: "system", Content: systemPrompt}, {Role: "system", Content: with}, {Role: "user", Content: q}}, New(m, set, nil).schema())
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%+v %q", a.ToolCalls, a.Content)
			if len(a.ToolCalls) == 0 || a.ToolCalls[0].Name != "manage_session" || a.ToolCalls[0].Arguments["action"] != want[0] || a.ToolCalls[0].Arguments["session"] != want[1] && (want[1] != "all" || a.ToolCalls[0].Arguments["agent"] != "all") {
				t.Fail()
			}
		})
	}
}

// TestSwitch: another current session, and its own voice, are its to change.
func TestSwitch(t *testing.T) {
	name := os.Getenv("ROUTE_MODEL")
	if name == "" {
		t.Skip("ROUTE_MODEL is not set")
	}
	const mac = `- agent id "this-mac": The user's own computer. Program claude. Sessions: Password vault (ready, Claude Desktop has it); Takeover test (ready, Ask Shalom has it); 3D Virtual Office (ready, Ask Shalom has it)
`
	with := strings.Replace(note, "Current session: agent id \"home/agents/coder\", session \"panes\"", mac+"Current session: agent id \"this-mac\", session \"Takeover test\" (Ask Shalom has it)", 1)
	for q, want := range map[string][3]string{
		"Switch to the password vault session":                                {"show_pane", "session", "Password vault"},
		"Open the side panel for the password vault":                          {"show_pane", "session", "Password vault"},
		"Open the side panel":                                                 {"set_screen", "action", "open_panel"},
		"Close the side panel":                                                {"set_screen", "action", "close_panel"},
		"Close it, I've seen enough of that panel":                            {"set_screen", "action", "close_panel"},
		"Hide the panel":                                                      {"set_screen", "action", "close_panel"},
		"Open this session on the right":                                      {"set_screen", "action", "open_panel"},
		"Show me the 3D view":                                                 {"set_screen", "action", "3d_on"},
		"Bring Ask Shalom to the front if it's in the back":                   {"show_app", "app", "Ask Shalom"},
		"Hey, can you show the office software that's in the back right now?": {"show_app", "app", "office"},
		"Show me the 3D Virtual Office session":                               {"show_pane", "session", "3D Virtual Office"},
		"Bring Chrome to the front":                                           {"show_app", "app", "Chrome"},
		"Let's try Fenrir":                                                    {"set_voice", "speaker", "fenrir"},
		"Remind me every ten minutes what is waiting for me":                  {"set_reminder", "minutes", "10"},
		"Use Sonnet for this session":                                         {"set_model", "model", "sonnet"},
		"Put the password vault session on high effort":                       {"set_model", "effort", "high"},
		"Snooze this session for ten minutes":                                 {"manage_session", "minutes", "10"},
		"Remind me about the password vault in an hour":                       {"manage_session", "minutes", "60"},
		"Stop reminding me":                                                   {"set_reminder", "minutes", "0"},
		"Can you speak a bit faster?":                                         {"set_voice", "pace", "faster"},
	} {
		t.Run(q, func(t *testing.T) {
			t.Parallel()
			m, done, err := models.New(name)
			if err != nil {
				t.Fatal(err)
			}
			defer done()
			set := tools.New(nil)
			set.Manage = func(context.Context, string, target.AgentRef, string, string, string) (string, error) { return "", nil }
			set.SetScreen = func(string) error { return nil }
			set.ShowApp = func(string, bool) (string, error) { return "", nil }
			set.SetVoice, set.Speakers = func(string, string) (string, error) { return "", nil }, []string{"heart", "michael", "fenrir"}
			set.SetReminder = func(int) (string, error) { return "", nil }
			set.SetModel = func(context.Context, string, target.AgentRef, string, string, string) (string, error) { return "", nil }
			a, err := m.Chat(t.Context(), []shalom.Message{{Role: "system", Content: systemPrompt}, {Role: "system", Content: with}, {Role: "user", Content: q}}, New(m, set, nil).schema())
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%+v %q", a.ToolCalls, a.Content)
			if len(a.ToolCalls) == 1 && strings.HasPrefix(q, "Open ") { // the app knows which one is named
				c := a.ToolCalls[0]
				if c.Name == "set_screen" && c.Arguments["action"] == "open_panel" || c.Name == "show_pane" && (c.Arguments["session"] == want[2] || want[2] == "open_panel" && c.Arguments["session"] == "Takeover test") {
					return
				}
			}
			if want[0] == "show_app" && len(a.ToolCalls) == 1 && a.ToolCalls[0].Name == "show_app" && strings.Contains(strings.ToLower(fmt.Sprint(a.ToolCalls[0].Arguments["app"])), strings.ToLower(want[2])) {
				return
			}
			if len(a.ToolCalls) == 0 || a.ToolCalls[0].Name != want[0] || fmt.Sprint(a.ToolCalls[0].Arguments[want[1]]) != want[2] {
				t.Fail()
			}
		})
	}
}
