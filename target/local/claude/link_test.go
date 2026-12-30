package claude

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLink(t *testing.T) {
	dir := t.TempDir()
	is := func(want string) {
		t.Helper()
		if got := LinkState(dir); got != want {
			t.Fatalf("%s, want %s", got, want)
		}
	}
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	is(LinkMissing)
	do(RemoveLink(dir))
	do(InstallLink(dir))
	is(LinkReady)
	module := filepath.Join(linkAt(dir), "hooks", "register.ts")
	do(os.WriteFile(module, []byte("older"), 0o600))
	is(LinkOld)
	do(InstallLink(dir))
	is(LinkReady)
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Fatal(left)
	}
	do(RemoveLink(dir))
	is(LinkMissing)
	// What isn't ours stays.
	mine := filepath.Join(linkAt(dir), "SKILL.md")
	do(os.MkdirAll(linkAt(dir), 0o755))
	do(os.WriteFile(mine, []byte("x"), 0o600))
	if InstallLink(dir) == nil || RemoveLink(dir) == nil {
		t.Fatal("took what isn't ours")
	}
	if _, err := os.Stat(mine); err != nil {
		t.Fatal(err)
	}
}
