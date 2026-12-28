package files

import (
	"testing"

	"github.com/dlebee/ask-shalom-poc/session"
)

func TestFind(t *testing.T) {
	fs := Find([]session.Message{
		{Role: "you", Text: "write a report to /etc/you.html"},
		{Role: "tool", Text: "Read: /home/agent/work/c3/.github/workflows/wasm.yml (1-50)"},
		{Role: "tool", Text: "Execute: cat /home/agent/x.html"},
		{Role: "agent", Text: "Look at `wasm.yml` and config.json. See https://example.com/a/page.html and ~/.grok/auth.json."},
		{Role: "tool", Text: "Edit: /home/agent/work/c3-review.html"},
		{Role: "tool", Text: "Write: src/main.go"},
		{Role: "agent", Text: "The page is at [`/home/agent/work/c3-review.html`](/home/agent/work/c3-review.html). A chart: `out/chart.png`, notes in `out/notes.md`."},
	})
	want := []File{
		{"out/notes.md", "notes.md", "doc", false},
		{"out/chart.png", "chart.png", "image", true},
		{"/home/agent/work/c3-review.html", "c3-review.html", "page", true},
		{"src/main.go", "main.go", "code", true},
		{"/home/agent/work/c3/.github/workflows/wasm.yml", "wasm.yml", "data", false},
	}
	if len(fs) != len(want) {
		t.Fatalf("%+v", fs)
	}
	for i := range want {
		if fs[i] != want[i] {
			t.Errorf("%d: %+v, want %+v", i, fs[i], want[i])
		}
	}
	for ask, name := range map[string]string{"": "chart.png", "review": "c3-review.html", "MAIN.go": "main.go", "the report": "chart.png"} {
		if f, ok := Pick(fs, ask); !ok || f.Name != name {
			t.Errorf("%q: %+v", ask, f)
		}
	}
	if _, ok := Pick(nil, ""); ok {
		t.Error("picked from nothing")
	}
}
