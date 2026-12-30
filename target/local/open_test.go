package local

import (
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

func TestQuestion(t *testing.T) {
	agent := session.Message{Role: session.RoleAgent, Text: "What's left is to merge."}
	line := `{"type":"assistant","uuid":"u","message":{"content":[{"type":"tool_use","id":"1","name":"AskUserQuestion","input":{"questions":[{"question":"Which one?"},{"question":"When?"}]}}]}}`
	for want, msgs := range map[string][]session.Message{
		"Auto mode stopped something, and Claude asks if it may go ahead this once.": {{Role: session.RoleYou, Text: "go"}, {Role: session.RoleBlocked, Text: "x"}, agent},
		"Which one? When?":                 entry([]byte(line), map[string]call{}),
		"Claude asks for your permission.": {{Role: session.RoleTool, Text: "Bash: ls"}},
		"Claude is asking you something.":  {{Role: session.RoleYou, Text: "go"}, agent},
	} {
		if got := question(msgs); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
}

func TestOpenThere(t *testing.T) {
	url := ""
	c := &claude{show: func(u string) error { url = u; return nil }}
	for _, x := range []struct{ host, state, want string }{
		{"local_ab-1", "needs-you", "claude://code/continue?session=local_ab-1"},
		{"local_ab-1", "idle", "claude://code/continue?session=local_ab-1"},
		{"", "idle", ""},
		{"local_a&window=new", "idle", ""},
	} {
		url = ""
		c.rows, c.at, c.now = []row{{Session: session.Session{Name: "a", State: x.state}, id: "1", host: x.host}}, time.Now(), time.Now
		err := (&client{c: c}).Open(t.Context(), "a")
		if url != x.want || (err == nil) != (x.want != "") {
			t.Errorf("%+v: %q %v", x, url, err)
		}
	}
}
