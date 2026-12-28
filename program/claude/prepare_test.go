package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPrepare(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".claude.json")
	if err := os.WriteFile(path, []byte(`{"userID":"u","projects":{"/other":{"x":1}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := (Program{}).Prepare(home, "/work"); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(path)
	var c struct {
		UserID                 string
		HasCompletedOnboarding bool
		Projects               map[string]map[string]any
	}
	if err := json.Unmarshal(b, &c); err != nil || c.UserID != "u" || !c.HasCompletedOnboarding || c.Projects["/other"]["x"] != 1.0 || c.Projects["/work"]["hasTrustDialogAccepted"] != true {
		t.Errorf("%v %s", err, b)
	}
	if err := (Program{}).Prepare(t.TempDir(), "/work"); err != nil {
		t.Errorf("no file yet: %v", err)
	}
}
