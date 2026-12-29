package backend_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/app/internal/fake"
	"github.com/dlebee/ask-shalom-poc/target"
	"github.com/dlebee/ask-shalom-poc/target/local"
)

// TestFileHere opens files of this computer through the app: those a session mentions, and no others.
func TestFileHere(t *testing.T) {
	home := t.TempDir()
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	work, err := os.MkdirTemp(here, "here-") // sessions in temporary folders aren't listed
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(work) })
	put := func(p, s string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), mode); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(home, "bin", "claude"), fmt.Sprintf("#!/bin/sh\necho '[{\"cwd\":%q,\"name\":\"one\",\"sessionId\":\"abcd-1\",\"status\":\"idle\"}]'\n", work), 0o755)
	put(filepath.Join(home, ".claude", "projects", "x", "abcd-1.jsonl"),
		`{"type":"assistant","uuid":"u","message":{"content":[{"type":"text","text":"The report is in out/report.md."}]}}`+"\n", 0o600)
	put(filepath.Join(work, "out", "report.md"), "all good", 0o600)
	put(filepath.Join(work, "out", "other.md"), "not mentioned", 0o600)
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("PATH", filepath.Join(home, "bin")+":/usr/bin:/bin")

	w := fake.Wiring(false)
	w.Open = target.Open
	b, err := backend.New(w, filepath.Join(home, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddComputer(); err != nil {
		t.Fatal(err)
	}
	p := backend.PaneRef{Target: local.Name, Namespace: local.Namespace, Agent: local.Name, Session: "one"}
	if v, err := b.OpenFile(p, "out/report.md"); err != nil || v.Text != "all good" {
		t.Errorf("%+v %v", v, err)
	}
	for _, path := range []string{"out/other.md", filepath.Join(work, "out", "other.md"), "/etc/hosts"} {
		if v, err := b.OpenFile(p, path); err == nil {
			t.Errorf("opened %s: %q", path, v.Text)
		}
	}
}
