package backend

import (
	"strings"
	"testing"
)

func TestGist(t *testing.T) {
	for in, want := range map[string]string{
		"":                              "",
		"All **38** tests pass.":        "All 38 tests pass.",
		"Two things broke:\n\n- a\n- b": "Two things broke …",
	} {
		if got := gist(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	long := gist(strings.Repeat("This is a sentence of some length. ", 30))
	if len(long) > 285 || !strings.HasSuffix(long, ". …") {
		t.Errorf("%q", long)
	}
}
