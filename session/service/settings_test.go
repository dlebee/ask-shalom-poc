package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsGuard(t *testing.T) {
	home, ctx := t.TempDir(), context.Background()
	t.Setenv("HOME", home)
	f := filepath.Join(home, "config.toml")
	g := &settingsGuard{file: "config.toml", copy: "kept", run: func(ctx context.Context, argv []string) (int, string, error) { return runHere(ctx, home, argv) }}
	for _, had := range []string{"", "mine"} {
		if had != "" {
			_ = os.WriteFile(f, []byte(had), 0o600)
		}
		if err := g.hold(ctx); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(f, []byte("theirs"), 0o600)
		if err := g.hold(ctx); err != nil { // a second one while the first is on must not keep "theirs"
			t.Fatal(err)
		}
		g.release(ctx)
		if b, _ := os.ReadFile(f); string(b) != had {
			t.Errorf("after one: %q, want %q", b, had)
		}
		_ = os.WriteFile(f, []byte("theirs"), 0o600)
		g.release(ctx)
		if b, _ := os.ReadFile(f); string(b) != had {
			t.Errorf("after both: %q, want %q", b, had)
		}
		if _, err := os.Stat(f + ".kept"); err == nil {
			t.Error("the copy is still there")
		}
	}
}
