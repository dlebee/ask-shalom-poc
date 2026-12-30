package here

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dlebee/ask-shalom-poc/session"
)

func TestFolder(t *testing.T) {
	home := Real(t.TempDir())
	for _, d := range []string{"code/my-app", "code/other_app", "Notes", "a/twin", "b/twin"} {
		_ = os.MkdirAll(filepath.Join(home, d), 0o755)
	}
	all := []session.Workspace{{Name: "my-app", Path: filepath.Join(home, "code/my-app")}, {Name: "x", Path: filepath.Join(home, "a/x")}, {Name: "y", Path: filepath.Join(home, "b/y")}}
	for in, want := range map[string]string{"": "", "home": "", "~/Notes": "Notes", home + "/code": "code", "my app": "code/my-app", "other app": "code/other_app", "notes": "Notes", "twin": "?", "nothing": "?", "~/nothing": "?"} {
		got, err := Folder(in, home, all)
		if want == "?" {
			if err == nil {
				t.Errorf("%q: %s", in, got)
			}
		} else if err != nil || got != filepath.Join(home, want) {
			t.Errorf("%q: %s %v", in, got, err)
		}
	}
	if n := NameFor("", "Fix the login page of the shop now", func(n string) bool { return n == "Fix the login page of the" }); n != "Fix the login page of the 2" {
		t.Error(n)
	}
}
