package claude

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/dlebee/ask-shalom-poc/target"
)

var _ target.Here = (*client)(nil)

func TestReadHere(t *testing.T) {
	c, list, home := machine(t)
	app := filepath.Join(home, "app")
	for _, d := range []string{"app/.git", "app/sub", ".ssh"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for p, s := range map[string]string{"app/sub/a.md": "in sub", "app/b.md": "in app", "c.md": "at home", ".ssh/key.txt": "secret", "app/big.txt": "0123456789"} {
		if err := os.WriteFile(filepath.Join(home, p), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(home, ".ssh", "key.txt"), filepath.Join(app, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(app, "pipe.txt"), 0o600); err != nil {
		t.Fatal(err)
	}
	*list = []listed{{app + "/sub", "one", "1111-1", 1, "idle", 0}}
	for p, want := range map[string]string{"a.md": "in sub", "b.md": "in app", "../b.md": "in app", "~/c.md": "at home", home + "/c.md": "at home"} {
		if at, b, err := c.ReadHere(t.Context(), "one", p, 8); err != nil || string(b) != want || !filepath.IsAbs(at) {
			t.Errorf("%s: %q %q %v", p, at, b, err)
		}
	}
	for p, want := range map[string]error{"none.md": target.ErrNoFile, "pipe.txt": target.ErrNoFile, "big.txt": target.ErrTooBig} {
		if _, _, err := c.ReadHere(t.Context(), "one", p, 8); !errors.Is(err, want) {
			t.Errorf("%s: %v", p, err)
		}
	}
	if _, b, err := c.ReadHere(t.Context(), "one", "link.txt", 8); err == nil {
		t.Errorf("a link to a secret: %q", b)
	}
}
