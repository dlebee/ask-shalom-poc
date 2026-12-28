package backend

import (
	"strings"
	"testing"
)

func TestYesNo(t *testing.T) {
	for s, want := range map[string][2]bool{
		"Yes.": {true, true}, "Yeah": {true, true}, "Yes, go ahead!": {true, true}, "Approve it.": {true, true},
		"No.": {false, true}, "Not yet.": {false, true}, "No, don’t do it.": {false, true},
		"Yes, but not on main": {false, false}, "Yes or no?": {false, false}, "What does it do?": {false, false}, "Yesterday": {false, false}, "": {false, false},
	} {
		if yes, clear := yesNo(s); yes != want[0] || clear != want[1] {
			t.Errorf("%q: %v %v", s, yes, clear)
		}
	}
}

func TestSpoken(t *testing.T) {
	got := spoken("## Result\nThe **tests** passed, see [the log](https://x.y/z) or https://a.b/c.\n\n```go\nfunc main() {}\n```\n\n- `reverse` is fine\n| a | b |\n|---|---|\n")
	if got != "Result\nThe tests passed, see the log or a link\nreverse is fine" {
		t.Errorf("%q", got)
	}
	long := spoken(strings.Repeat("This sentence has about forty characters. ", 20))
	if len(long) > spokenLen+40 || !strings.HasSuffix(long, "characters. The rest is on your screen.") {
		t.Errorf("%q", long)
	}
}

func TestAnswerOnScreen(t *testing.T) {
	grok := `     ❯ run the tests                                          1:28 AM
     ◆ Ran go test ./...
     The tests passed.                                       1:28 AM
     Nothing else to do.
     Worked for 8.6s
  ╭──────────────╮
  │ ❯            │
  ╰── always-approve ─╯
  Tab/→:accept suggestion  │  Shift+Tab:mode  │  Ctrl+x:shortcuts   [unified]`
	if got := answerOnScreen(strings.Split(grok, "\n")); got != "The tests passed.\nNothing else to do." {
		t.Errorf("%q", got)
	}
}
