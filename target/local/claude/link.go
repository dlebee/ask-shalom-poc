package claude

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Ask Shalom Link is a small Claude Code extension (link/) for sessions that are open in Claude: loaded in one, it
// takes the messages this app leaves for it (send.go). Claude loads what is in its skills folder into every
// session it starts from then on, so installing it is copying it there, and only the owner does that, in Settings.

//go:embed all:link
var link embed.FS

const linkName = "ask-shalom-link"

// The states of the link.
const (
	LinkMissing = "missing"
	LinkOld     = "old" // of another version of this app
	LinkReady   = "installed"
)

// ClaudeDir is where Claude Code keeps what is the owner's own.
func ClaudeDir() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

func linkAt(claudeDir string) string { return filepath.Join(claudeDir, "skills", linkName) }

// linkFiles calls f with every file of the link, by its path in it.
func linkFiles(f func(name string, b []byte) error) error {
	root, err := fs.Sub(link, "link")
	if err != nil {
		return err
	}
	return fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(root, name)
		if err != nil {
			return err
		}
		return f(name, b)
	})
}

// LinkState says whether the link is installed.
func LinkState(claudeDir string) string {
	at := linkAt(claudeDir)
	if _, err := os.Stat(at); err != nil {
		return LinkMissing
	}
	state := LinkReady
	_ = linkFiles(func(name string, want []byte) error {
		if got, err := os.ReadFile(filepath.Join(at, name)); err != nil || !bytes.Equal(got, want) {
			state = LinkOld
		}
		return nil
	})
	return state
}

// ours fails for a folder of that name that somebody else put there.
func ours(at string) error {
	st, err := os.Lstat(at)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var p struct {
		Name string `json:"name"`
	}
	b, _ := os.ReadFile(filepath.Join(at, ".claude-plugin", "plugin.json"))
	if _ = json.Unmarshal(b, &p); !st.IsDir() || p.Name != linkName {
		return fmt.Errorf("%s is something else; move it away first", at)
	}
	return nil
}

// InstallLink puts this app's version there, whole or not at all.
func InstallLink(claudeDir string) error {
	at := linkAt(claudeDir)
	if err := ours(at); err != nil {
		return err
	}
	if err := os.MkdirAll(claudeDir, 0o700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(claudeDir, linkName+"-*") // not in skills: Claude would load it from there
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	err = linkFiles(func(name string, b []byte) error {
		to := filepath.Join(tmp, "new", name)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o644)
	})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		return err
	}
	if err := os.Rename(at, filepath.Join(tmp, "old")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(filepath.Join(tmp, "new"), at)
}

// RemoveLink takes it away again. Sessions that are open keep it until they close.
func RemoveLink(claudeDir string) error {
	at := linkAt(claudeDir)
	if err := ours(at); err != nil {
		return err
	}
	return os.RemoveAll(at)
}
