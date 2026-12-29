package main

import "testing"

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		said, heard string
		wrong, all  int
	}{
		{"Open the other pane.", "open the other pane", 0, 4},
		{"Open the other pane.", "Open the other pain.", 1, 4},
		{"Open the other pane.", "", 4, 4},
		{"Open the other pane.", "the other pane please", 2, 4},
		{"It's in the kubeconfig, okay? Don't stop. Two, three.", "its in the kube config ok dont stop 2 3", 0, 9},
		{"", "hello there", 2, 0},
	} {
		if _, w, n := compare(c.said, c.heard); w != c.wrong || n != c.all {
			t.Errorf("%q / %q: %d of %d", c.said, c.heard, w, n)
		}
	}
}
