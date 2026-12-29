package kevaso

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/target"
)

// A config picked from the list is saved as "~/...", and has to be found there.
func TestOpenFromHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("contexts: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(target.Ref{Config: "~/config.yaml", Context: "x"}); err == nil || !strings.Contains(err.Error(), `no context "x"`) {
		t.Fatal(err)
	}
}
