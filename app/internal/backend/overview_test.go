package backend

import (
	"slices"
	"testing"
)

func TestTail(t *testing.T) {
	got := tail([]string{"a", "", "b  ", "   ", "c"}, 2)
	if !slices.Equal(got, []string{"b", "c"}) {
		t.Fatalf("%q", got)
	}
	if got := tail(nil, 2); len(got) != 0 {
		t.Fatalf("%q", got)
	}
}
