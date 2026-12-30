package backend_test

import (
	"encoding/base64"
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
		`{"type":"assistant","uuid":"u","message":{"content":[{"type":"text","text":"The report is in out/report.md, printed: out/report.pdf, and out/broken.pdf."}]}}`+"\n", 0o600)
	put(filepath.Join(work, "out", "report.md"), "all good", 0o600)
	put(filepath.Join(work, "out", "report.pdf"), "%PDF-1.7 pages", 0o600)
	put(filepath.Join(work, "out", "broken.pdf"), "<html>", 0o600)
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
	if v, err := b.OpenFile(p, "out/report.md", ""); err != nil || v.Text != "all good" {
		t.Errorf("%+v %v", v, err)
	}
	pdf, err := b.OpenFile(p, "out/report.pdf", "")
	if err != nil || pdf.Data != "data:application/pdf;base64,"+base64.StdEncoding.EncodeToString([]byte("%PDF-1.7 pages")) {
		t.Errorf("%+v %v", pdf, err)
	}
	if v, err := b.OpenFile(p, "out/report.pdf", pdf.Version); err != nil || !v.Same || v.Data != "" {
		t.Errorf("unchanged: %+v %v", v, err)
	}
	put(filepath.Join(work, "out", "report.pdf"), "%PDF-1.7 more", 0o600)
	if v, err := b.OpenFile(p, "out/report.pdf", pdf.Version); err != nil || v.Same || v.Data == "" {
		t.Errorf("changed: %+v %v", v, err)
	}
	if v, err := b.OpenFile(p, "out/broken.pdf", ""); err == nil {
		t.Errorf("not a PDF: %+v", v)
	}
	for _, path := range []string{"out/other.md", filepath.Join(work, "out", "other.md"), "/etc/hosts"} {
		if v, err := b.OpenFile(p, path, ""); err == nil {
			t.Errorf("opened %s: %q", path, v.Text)
		}
	}
}
