package service

import (
	"strings"
	"testing"
)

// Claude Code 2.1.358, after a switch: what was said stays above the empty message box.
const claudeSwitched = `❯ /model opus
  ⎿  Set model to Opus 5.6 and saved as your default for new sessions

────────────────────
❯
────────────────────
  ⏵⏵ auto mode on (shift+tab to cycle)`

func TestScreenLines(t *testing.T) {
	got := screenLines("❯ /model opus\n  ⎿ \u00a0Set model to Opus 5.6\n❯\u00a0  \n\n")
	if len(got) != 3 || got[1] != "  ⎿  Set model to Opus 5.6" || got[2] != "❯" {
		t.Fatalf("%q", got)
	}
}

func TestTyping(t *testing.T) {
	for s, want := range map[string]bool{
		claudeSwitched: false,
		strings.Replace(claudeSwitched, "\n❯\n", "\n❯ /model opus\n", 1):          true,
		"╭────╮\n│ ❯ /model grok-4.7 256k            │\n╰────╯\n  Enter:send now": true,
		"╭────╮\n│ ❯                                 │\n╰────╯\n  Shift+Tab:mode": false,
		"": false,
	} {
		if got := typing(strings.Split(s, "\n")); got != want {
			t.Errorf("%v for\n%s", got, s)
		}
	}
}

func TestAnswerTo(t *testing.T) {
	screen := strings.Split(claudeSwitched, "\n")
	if got := answerTo("/model opus", screen); len(got) != 6 || !strings.Contains(got[0], "Set model to Opus") {
		t.Fatalf("%q", got)
	}
	// The answer to an earlier command is not taken for this one's.
	if got := answerTo("/model sonnet", append(screen[:2:2], "❯ /model sonnet", "", "❯")); len(got) != 2 {
		t.Fatalf("%q", got)
	}
	if got := answerTo("/model haiku", screen); got != nil {
		t.Fatalf("%q", got)
	}
}
