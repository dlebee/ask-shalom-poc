package folder

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, at, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNothingOutside(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "project")
	put(t, filepath.Join(dir, "src/a.go"), "package a")
	put(t, filepath.Join(dir, ".env.local"), "KEY=1")
	put(t, filepath.Join(dir, ".git/config"), "x")
	put(t, filepath.Join(dir, "deploy.pem"), "x")
	put(t, filepath.Join(base, "project-two/b.txt"), "outside")
	put(t, filepath.Join(base, "other.txt"), "outside")
	for from, to := range map[string]string{"out.txt": "../other.txt", "up": "..", "full": filepath.Join(base, "other.txt"), "fine": "src", "key.txt": ".env.local", "two": "../project-two"} {
		if err := os.Symlink(to, filepath.Join(dir, from)); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"../other.txt", "src/../../other.txt", filepath.Join(base, "other.txt"), "/etc/passwd", "~/x", "out.txt", "full", "up/other.txt", "two/b.txt", ".env.local", "key.txt", ".git/config", "deploy.pem", "src", "", "none"} {
		if _, b, err := Read(dir, p, 1000); err == nil {
			t.Errorf("%q was read: %s", p, b)
		}
	}
	for _, p := range []string{"src/a.go", "fine/a.go", "./src/a.go"} {
		if at, b, err := Read(dir, p, 1000); err != nil || string(b) != "package a" || !strings.HasSuffix(at, "/project/src/a.go") {
			t.Errorf("%q: %s %s %v", p, at, b, err)
		}
	}
	if _, _, err := Read(dir, "src/a.go", 3); err == nil {
		t.Error("too big, and read")
	}
	v, err := Look(t.Context(), dir, []string{"", "up", "..", "/etc", "fine", "two"})
	if err != nil {
		t.Fatal(err)
	}
	for i, d := range v.Dirs {
		if good := i == 0 || i == 4; good != (d.Error == "") || !good && len(d.Entries) > 0 {
			t.Errorf("%+v", d)
		}
	}
	closed := map[string]bool{}
	for _, e := range v.Dirs[0].Entries {
		closed[e.Name] = e.Closed
	}
	for n, want := range map[string]bool{"out.txt": true, "up": true, "full": true, "key.txt": true, ".env.local": true, "deploy.pem": true, "src": false, "fine": false} {
		if got, there := closed[n]; got != want || !there {
			t.Errorf("%s: closed %v, there %v", n, got, there)
		}
	}
	if e := v.Dirs[0].Entries; !e[0].Dir || e[0].Name != "fine" || e[1].Name != "src" {
		t.Errorf("%+v", e)
	}
}

func TestSettingsFolders(t *testing.T) {
	base := t.TempDir()
	put(t, filepath.Join(base, ".claude/settings.json"), "{}")
	put(t, filepath.Join(base, ".claude/worktrees/one/a.txt"), "a")
	if _, _, err := Read(filepath.Join(base, ".claude"), "settings.json", 100); err == nil {
		t.Error("settings were read")
	}
	if _, _, err := Read(filepath.Join(base, ".claude/worktrees/one"), "a.txt", 100); err != nil {
		t.Error(err)
	}
	if _, err := Look(t.Context(), filepath.Join(base, "gone"), []string{""}); err == nil {
		t.Error("a folder that isn't there")
	}
}

func TestGit(t *testing.T) {
	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if b, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	dir := filepath.Join(repo, "app")
	put(t, filepath.Join(repo, ".gitignore"), "out/\n*.log\n")
	put(t, filepath.Join(repo, "README.md"), "x")
	for _, f := range []string{"src/a.go", "src/gone.go", "old name.txt"} {
		put(t, filepath.Join(dir, f), "a "+f)
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-qm", "one")
	put(t, filepath.Join(dir, "src/a.go"), "b")
	put(t, filepath.Join(repo, "README.md"), "outside the session's folder")
	put(t, filepath.Join(dir, "out/page.html"), "x")
	put(t, filepath.Join(dir, "x.log"), "x")
	put(t, filepath.Join(dir, "fresh/deep/n.txt"), "x")
	if err := os.Remove(filepath.Join(dir, "src/gone.go")); err != nil {
		t.Fatal(err)
	}
	git("mv", "app/old name.txt", "app/new name.txt")
	v, err := Look(t.Context(), dir, []string{"", "src", "out", "fresh"})
	if err != nil || !v.Git {
		t.Fatal(v, err)
	}
	got := map[string]string{}
	for _, d := range v.Dirs {
		for _, e := range d.Entries {
			got[e.Path] = e.Change
			if e.Ignored {
				got[e.Path] += "ignored"
			}
		}
	}
	want := map[string]string{"src": "changed", "src/a.go": "changed", "out": "ignored", "out/page.html": "ignored", "x.log": "ignored", "fresh": "new", "fresh/deep": "new", "new name.txt": "changed"}
	if len(got) != len(want) {
		t.Error(got)
	}
	for p, w := range want {
		if got[p] != w {
			t.Errorf("%s: %q, not %q", p, got[p], w)
		}
	}
	var list []string
	for _, c := range v.Changes {
		list = append(list, c.Path+" "+c.Change)
	}
	if s := strings.Join(list, ", "); s != "fresh new, new name.txt changed, src/a.go changed, src/gone.go deleted" {
		t.Error(s)
	}
}
