package session

import "testing"

func TestAloud(t *testing.T) {
	for in, want := range map[string]string{
		"Which? · Two": "Which?. Two",
		"Run this command?" + Fence("sh", "ls -l"):                         "Run this command? ls -l",
		"Run this command? It says: “Look”" + Fence("sh", "ls\n```\nrm x"): "Run this command? It says: “Look” All of it is on your screen.",
	} {
		if got := Aloud(in); got != want {
			t.Errorf("%q", got)
		}
	}
}
