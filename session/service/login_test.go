package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/session"
)

func TestDeposit(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	file := program.LoginDelivery{Key: "auth.json", File: ".grok/auth.json"}
	step := func(what string, want bool) {
		t.Helper()
		if got, err := Deposit(dir, home, file); err != nil || got != want {
			t.Fatalf("%s: %v %v, want %v", what, got, err, want)
		}
	}
	dst := filepath.Join(home, ".grok/auth.json")
	step("no secret", false)
	os.WriteFile(filepath.Join(dir, "auth.json"), []byte("one"), 0o644)
	step("first", true)
	if st, err := os.Stat(dst); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", st, err)
	}
	// The program refreshed its token: the same secret must not put the old one back.
	os.WriteFile(dst, []byte("refreshed"), 0o600)
	step("unchanged", false)
	if b, _ := os.ReadFile(dst); string(b) != "refreshed" {
		t.Fatalf("overwrote the refreshed token: %q", b)
	}
	os.WriteFile(filepath.Join(dir, "auth.json"), []byte("two"), 0o644)
	step("signed in again", true)
	if b, _ := os.ReadFile(dst); string(b) != "two" {
		t.Fatalf("%q", b)
	}

	home = t.TempDir()
	os.WriteFile(filepath.Join(dir, "token"), []byte("a'b\n"), 0o644)
	if ok, err := Deposit(dir, home, program.LoginDelivery{Key: "token", Env: "TOKEN"}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, session.LoginEnv)); strings.TrimSpace(string(b)) != `export TOKEN='a'\''b'` {
		t.Fatalf("%q", b)
	}
}
