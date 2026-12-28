package service

import (
	"strings"
	"testing"
)

func TestNote(t *testing.T) {
	if got := note("  Tests pass,\x1b[31m now\u202e the  docs \xff"); got != "Tests pass, [31m now the docs" {
		t.Errorf("%q", got)
	}
	if got := []rune(note(strings.Repeat("é", 500))); len(got) != 160 {
		t.Errorf("%d long", len(got))
	}
	for in, want := range map[string]int{"60": 60, "0": 0, "100": 100, "101": -1, "": -1, "-1": -1} {
		got := -1
		if p := percent(in); p != nil {
			got = *p
		}
		if got != want {
			t.Errorf("percent %q: %d", in, got)
		}
	}
}
