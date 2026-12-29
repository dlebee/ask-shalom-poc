package grok

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/session"
)

func TestParseTranscript(t *testing.T) {
	// Printed by `grok export` 2.0.25, plus a second tool and a code block.
	got := Program{}.ParseTranscript("## User\n\ndownload the page\n\n## Tools\n\n- Execute: curl -s http://example.com -o out.html\n- Execute: cat <<X\n- not a tool? it is an item\n\n## Assistant\n\nDone:\n\n```md\n## User\n```\n\n## User\n\nsecond question\nwith lines\n")
	want := []session.Message{
		{Role: "you", Text: "download the page"},
		{Role: "tool", Text: "Execute: curl -s http://example.com -o out.html"},
		{Role: "tool", Text: "Execute: cat <<X"},
		{Role: "tool", Text: "not a tool? it is an item"},
		{Role: "agent", Text: "Done:\n\n```md\n## User\n```"},
		{Role: "you", Text: "second question\nwith lines"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%+v", got)
	}
	if m := (Program{}).ParseTranscript(""); len(m) != 0 {
		t.Fatalf("%+v", m)
	}
}

// Runs the real command on Grok's files, with a stand-in for grok itself.
func TestTimes(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("no jq")
	}
	d := t.TempDir()
	for name, text := range map[string]string{
		"sessions/w/prompt_history.jsonl": `{"timestamp":"2026-12-29T03:00:00Z","session_id":"s","prompt":"first"}
{"timestamp":"2026-12-29T03:00:01Z","session_id":"other","prompt":"second"}
{"timestamp":"2026-12-29T03:00:05Z","session_id":"s","prompt":"second\nline"}
{"timestamp":"2026-12-29T03:01:00Z","session_id":"s","prompt":"third"}
`,
		"agent-host/sessions/s/usage.json": `{"turns":[{"endedAt":"2026-12-29T03:00:10.500Z"},{"endedAt":"2026-12-29T03:00:20Z"}]}`,
		"bin/grok":                         "#!/bin/sh\nprintf '## User\\n\\nfirst\\n\\n## Tools\\n\\n- Shell: ls\\n\\n## Assistant\\n\\none\\n\\n## User\\n\\nsecond\\nline\\n\\n## Assistant\\n\\ntwo\\n\\n## User\\n\\nthird\\n\\n## Assistant\\n\\nstill going\\n'\n",
	} {
		p := filepath.Join(d, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GROK_HOME", d)
	t.Setenv("PATH", filepath.Join(d, "bin")+":"+os.Getenv("PATH"))
	argv := Program{}.Transcript("s")
	out, err := exec.Command(argv[0], argv[1:]...).Output()
	if err != nil {
		t.Fatal(err)
	}
	var took []int64
	for _, m := range (Program{}).ParseTranscript(string(out)) {
		took = append(took, m.Took)
	}
	// you, tool, one (10.5 s) / you, two (15 s, though asked while the first was going) / you, not over
	if want := []int64{0, 0, 10500, 0, 15000, 0, 0}; !slices.Equal(took, want) {
		t.Fatalf("%v\n%s", took, out)
	}
	// Without any of those files it is the conversation alone.
	t.Setenv("GROK_HOME", t.TempDir())
	out, err = exec.Command(argv[0], argv[1:]...).Output()
	if err != nil || !strings.Contains(string(out), "## User") {
		t.Fatal(err, string(out))
	}
	if ms := (Program{}).ParseTranscript(string(out)); len(ms) != 7 || ms[0].At != "" {
		t.Fatalf("%+v", ms)
	}
}
