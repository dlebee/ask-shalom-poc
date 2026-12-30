package backend_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/app/internal/door"
	"github.com/dlebee/ask-shalom-poc/app/internal/fake"
)

func TestTerminals(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("ASK_SHALOM_SESSION", "Deploy")
	b, err := backend.New(fake.Wiring(true), filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp("/tmp", "door") // a socket's path has to be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	call := func(args ...string) (int, string, string) {
		var out, bad bytes.Buffer
		code := door.Call(dir, args, &out, &bad)
		return code, out.String(), bad.String()
	}
	if code, _, bad := call("true"); code != 125 || !strings.Contains(bad, "isn't open") {
		t.Fatal(code, bad)
	}
	fronts := 0
	b.OpenDoor(dir, func() { fronts++ })
	if code, out, bad := call(`printf '\033[32mgreen\033[0m\n'; test -t 0 && echo tty; exit 3`); code != 3 || !strings.HasPrefix(out, "green\ntty\n") || bad != "" || fronts != 1 {
		t.Fatalf("%d %q %q %d", code, out, bad, fronts)
	}
	if code, out, _ := call("echo", "it's", "a b"); code != 0 || out != "it's a b\n" {
		t.Fatalf("%d %q", code, out)
	}
	list := b.Terminals()
	if len(list) != 2 || list[0].Session != "Deploy" {
		t.Fatalf("%+v", list)
	}
	for _, x := range list {
		b.CloseTerminal(x.ID)
	}
	type result struct {
		code     int
		out, bad string
	}
	start := func(c string) (chan result, string) {
		done := make(chan result, 1)
		go func() { code, out, bad := call(c); done <- result{code, out, bad} }()
		for end := time.Now().Add(5 * time.Second); len(b.Terminals()) == 0; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("no terminal")
			}
		}
		return done, b.Terminals()[0].ID
	}
	done, id := start("read x; echo got $x") // the user answers it
	if err := b.RunType(id, "yes\r"); err != nil {
		t.Fatal(err)
	}
	if r := <-done; r.code != 0 || !strings.Contains(r.out, "got yes") {
		t.Fatalf("%+v", r)
	}
	b.CloseTerminal(id)
	done, id = start("echo up; sleep 60")
	if c, err := b.RunRead(context.Background(), id, 0); err != nil || !strings.Contains(string(c.Data), "up") {
		t.Fatal(err)
	}
	b.CloseTerminal(id) // or doesn't want it
	if r := <-done; r.code != 125 || !strings.Contains(r.bad, "the user stopped it") || len(b.Terminals()) != 0 {
		t.Fatalf("%+v", r)
	}
	if st, err := os.Stat(filepath.Join(dir, "terminal.sock")); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatal(st, err)
	}
}
