package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/session"
)

// The owner signs in on their own machine, in the app. The app saves the login as a secret on the
// target, the target mounts it at LoginDir, and KeepLogin places it where the program looks for it.
// Nobody signs in inside the agent.

// loginMark is the tmux server option that says when a login was last placed.
const loginMark = "@ask_shalom_login"

// Deposit places the mounted login for a program, under home. It writes only when the secret has
// changed since the last time: a program refreshes its own token file, and that must survive.
func Deposit(dir, home string, d program.LoginDelivery) (changed bool, err error) {
	if d.Key == "" {
		return false, nil
	}
	data, err := os.ReadFile(filepath.Join(dir, d.Key))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil // not signed in yet
	}
	if err != nil {
		return false, err
	}
	sum := sha256.Sum256(data)
	want := hex.EncodeToString(sum[:])
	mark := filepath.Join(home, session.LoginMark)
	if b, err := os.ReadFile(mark); err == nil && string(b) == want {
		return false, nil
	}
	if d.File != "" {
		if err := writePrivate(filepath.Join(home, d.File), data); err != nil {
			return false, err
		}
	}
	if d.Env != "" {
		line := "export " + d.Env + "=" + Quote([]string{strings.TrimSpace(string(data))}) + "\n"
		if err := writePrivate(filepath.Join(home, session.LoginEnv), []byte(line)); err != nil {
			return false, err
		}
	}
	return true, writePrivate(mark, []byte(want))
}

// writePrivate replaces a file in one step, readable by its owner only.
func writePrivate(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".login-*") // 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// KeepLogin deposits the login now and whenever its secret changes, until ctx ends, and
// marks the tmux server each time, which is how the service (the sidecar, on Kubernetes) knows.
func KeepLogin(ctx context.Context, tm Tmux, dir string, d program.LoginDelivery) {
	home, err := os.UserHomeDir()
	if err != nil {
		log.Printf("login: %v", err)
		return
	}
	placed := false // not yet marked on the tmux server
	for {
		switch changed, err := Deposit(dir, home, d); {
		case err != nil:
			log.Printf("login: %v", err)
		case changed:
			log.Printf("login: placed for the program")
			placed = true
		}
		if placed && tm.SetMark(ctx, loginMark, time.Now().UTC().Format(time.RFC3339Nano)) == nil {
			placed = false
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// withLogin runs a session's command with the login's environment variable, when there is one. The
// value stays in a private file: it is never on a command line.
func withLogin(cmd string) string {
	f := `"$HOME/` + session.LoginEnv + `"`
	return "if [ -r " + f + " ]; then . " + f + "; fi; exec " + cmd
}

// Prepare sets up the program's home in an agent. Never call it on a person's own machine: it changes
// the program's settings there.
func Prepare(prog program.Program, workdir string) {
	p, ok := prog.(program.Preparer)
	if !ok {
		return
	}
	home, err := os.UserHomeDir()
	if err == nil {
		err = p.Prepare(home, workdir)
	}
	if err != nil {
		log.Printf("preparing %s: %v", prog.Kind(), err)
	}
}
