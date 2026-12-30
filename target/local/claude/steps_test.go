package claude

import (
	"bufio"
	"slices"
	"strings"
	"testing"
)

// TestSteps: the tools at work are known by themselves and by the end of a long command, without the files in it.
func TestSteps(t *testing.T) {
	use := func(answer, id, name, in string) string {
		return `{"type":"assistant","uuid":"` + id + `","message":{"id":"` + answer + `","content":[{"type":"tool_use","id":"` + id + `","name":"` + name + `","input":` + in + `}]}}`
	}
	done := func(id string) string {
		return `{"type":"user","uuid":"r` + id + `","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","content":"ok"}]}}`
	}
	long := "Bash: cat > a.ts <<'E'\n" + strings.Repeat("x=1; ", 100) + "\nnpm run build"
	lines := []string{
		use("m0", "cut", "Bash", `{"command":"sleep 9"}`), // never got its result
		use("m1", "a", "Bash", `{"command":"cat > a.ts <<'E'\ngo test ./...\nE\n`+strings.Repeat("x=1; ", 100)+`\nnpm run build"}`),
		use("m1", "b", "Plan", `{}`),
	}
	for _, c := range []struct {
		more string
		want []string
	}{
		{"", []string{long, "Plan: "}},
		{done("b"), []string{long}},
		{done("a"), []string{long, "Plan: "}}, // none is at work: those used last
		{`{"type":"assistant","uuid":"z","message":{"id":"m2","content":[{"type":"text","text":"Built."}]}}`, nil},
	} {
		if c.more != "" {
			lines = append(lines, c.more)
		}
		if _, got, err := said(bufio.NewReader(strings.NewReader(strings.Join(lines, "\n")))); err != nil || !slices.Equal(got.last, c.want) {
			t.Fatalf("%q %v", got, err)
		}
	}
}
