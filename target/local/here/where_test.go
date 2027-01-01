package here

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/dlebee/ask-shalom-poc/target"
)

// Without room for any of it, a file is only found.
func TestReadWhere(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("words"), 0o600); err != nil {
		t.Fatal(err)
	}
	if at, b, err := Read(dir, []string{dir}, "a.txt", 0); at != p || b != nil || !errors.Is(err, target.ErrTooBig) {
		t.Errorf("%q %q %v", at, b, err)
	}
}
