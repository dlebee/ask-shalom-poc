package claude

import "testing"

// TestRuns: what a session started by a command is its helper, not a session.
func TestRuns(t *testing.T) {
	c := &claude{above: func() map[int]int { return map[int]int{30: 20, 20: 10, 10: 1, 40: 1, 60: 50, 50: 1} }}
	list := []listing{{ID: "vault", PID: 10}, {ID: "run1", PID: 30, CWD: "/x/next-release"}, {ID: "terminal", PID: 40}, {ID: "known", PID: 20}, {ID: "alone", PID: 60}}
	rest, by := c.runs(list, map[string]record{"vault": {ID: "a"}, "known": {ID: "b"}})
	if len(rest) != 4 || len(by["vault"]) != 1 || by["vault"][0].Task != "Claude in next-release" {
		t.Fatal(rest, by)
	}
}
