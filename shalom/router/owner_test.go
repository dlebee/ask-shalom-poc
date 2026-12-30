package router

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/models"
	"github.com/dlebee/ask-shalom-poc/shalom/tools"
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
