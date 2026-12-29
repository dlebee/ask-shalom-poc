package target

import "testing"

func TestPath(t *testing.T) {
	t.Setenv("HOME", "/home/ada")
	for in, want := range map[string]string{"~/.kevaso/config.yaml": "/home/ada/.kevaso/config.yaml", "/etc/x": "/etc/x", "": "", "~bob/x": "~bob/x"} {
		if got := Path(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
