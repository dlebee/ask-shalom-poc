package claude

import (
	"bufio"
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/session"
)

func TestPlan(t *testing.T) {
	use := func(id, name, in string) string {
		return `{"type":"assistant","uuid":"u` + id + `","message":{"id":"m` + id + `","content":[{"type":"tool_use","id":"` + id + `","name":"` + name + `","input":` + in + `}]}}`
	}
	result := func(id, said string) string {
		return `{"type":"user","uuid":"r` + id + `","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","content":` + said + `}]}}`
	}
	steps := `[{"content":"Read","status":"in_progress"},{"content":"Write","status":"pending"},{"content":"Test","status":"pending"}]`
	const desk = "mcp__ccd_turn__update_plan"
	for _, c := range []struct {
		lines   []string
		want    session.Plan
		printed string
	}{
		{[]string{use("1", desk, `{"scope":"x","items":`+steps+`}`), result("1", `"Plan shown (3 steps)."`)}, session.Plan{Done: 0, Total: 3, Now: "Read"}, ""},
		{[]string{use("1", desk, `{"items":`+steps+`}`), use("2", desk, `{"advance":true}`)}, session.Plan{Done: 1, Total: 3, Now: "Write"}, ""},
		{[]string{use("1", desk, `{"items":`+steps+`}`), use("2", desk, `{"done":[1,2],"start":3}`), use("3", "Bash", `{"command":"go test"}`), result("3", `[{"type":"text","text":"ok 3/4"}]`)}, session.Plan{Done: 2, Total: 3, Now: "Test"}, "ok 3/4"},
		{[]string{use("1", "TodoWrite", `{"todos":`+steps+`}`), use("2", desk, `{"done":[0,9,-1]}`)}, session.Plan{Done: 0, Total: 3, Now: "Read"}, ""},
	} {
		_, got, err := said(bufio.NewReader(strings.NewReader(strings.Join(c.lines, "\n"))))
		if err != nil || got.plan.now() == nil || *got.plan.now() != c.want || got.printed != c.printed {
			t.Errorf("%+v %q %v, want %+v", got.plan.now(), got.printed, err, c.want)
		}
	}
	if _, got, _ := said(bufio.NewReader(strings.NewReader(use("1", "Bash", `{"command":"ls"}`)))); got.plan.now() != nil {
		t.Error("it made no plan")
	}
}
