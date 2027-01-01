package folder

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAt(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc", filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]string{"": dir, "src": dir + "/src", "out": dir + "/out", "none": "", "../x": "", "/etc": ""} {
		if at, err := At(dir, rel); at != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q, %v", rel, at, err)
		}
	}
}
