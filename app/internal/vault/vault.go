// Package vault uses credential-vault, when it is on this Mac: which vaults there are, whether they are
// open, and asking for one to be opened. That is always the owner's own yes (Touch ID), and nothing in a vault
// ever comes here: open, it works for the tools and configs on this Mac, ours included.
package vault

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Pairing is the name to pair this app under. credential-vault keeps that pairing's code in a file named after it,
// which only its own helper reads.
const Pairing = "Ask Shalom"

type Vault struct {
	Name string `json:"name"`
	Open bool   `json:"open"`
}

type State struct {
	Installed bool    `json:"installed"`
	Running   bool    `json:"running"`
	Paired    bool    `json:"paired"` // it may ask to open a vault
	Version   string  `json:"version,omitempty"`
	Vaults    []Vault `json:"vaults"`
}

type Keeper struct{ helper, code string }

// New finds credential-vault in the usual places.
func New() *Keeper {
	home, _ := os.UserHomeDir()
	k := &Keeper{code: filepath.Join(home, ".cv", "mcp", "ask-shalom.token")}
	for _, dir := range []string{"/Applications", filepath.Join(home, "Applications")} {
		p := filepath.Join(dir, "credential-vault.app", "Contents", "MacOS", "cv")
		if _, err := os.Stat(p); err == nil {
			k.helper = p
			break
		}
	}
	return k
}

func (k *Keeper) State(ctx context.Context) State {
	s := State{Installed: k.helper != "", Vaults: []Vault{}}
	if !s.Installed {
		return s
	}
	_, err := os.Stat(k.code)
	s.Paired = err == nil
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, k.helper, "status").Output()
	var got struct {
		Version string
		Vaults  []struct{ Name, State string }
	}
	if err != nil || json.Unmarshal(out, &got) != nil {
		return s
	}
	s.Running, s.Version = true, got.Version
	for _, v := range got.Vaults {
		s.Vaults = append(s.Vaults, Vault{Name: v.Name, Open: v.State == "open"})
	}
	return s
}

// Open asks the owner to open a vault, for reason, and waits for the answer.
func (k *Keeper) Open(ctx context.Context, name, reason string) error {
	if k.helper == "" {
		return errors.New("credential-vault isn't installed on this Mac")
	}
	if _, err := os.Stat(k.code); err != nil {
		return fmt.Errorf("credential-vault doesn't know this app yet: add a pairing named %q in its Settings, under MCP", Pairing)
	}
	ctx, cancel := context.WithTimeout(ctx, 75*time.Second) // it waits a minute for the touch
	defer cancel()
	c := mcp.NewClient(&mcp.Implementation{Name: "ask-shalom", Version: "0.1"}, nil)
	s, err := c.Connect(ctx, &mcp.CommandTransport{Command: exec.Command(k.helper, "mcp", "--token-file", k.code)}, nil)
	if err != nil {
		return fmt.Errorf("credential-vault: %w", err)
	}
	defer s.Close()
	r, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "unlock_vault", Arguments: map[string]any{"vault": name, "reason": reason}})
	if err != nil {
		return fmt.Errorf("credential-vault: %w", err)
	}
	text := ""
	for _, x := range r.Content {
		if t, ok := x.(*mcp.TextContent); ok {
			text += t.Text
		}
	}
	var got struct{ Result, Message string }
	if json.Unmarshal([]byte(text), &got) != nil {
		got.Message = text
	}
	if !r.IsError {
		switch got.Result {
		case "unlocked", "already-open", "extended":
			return nil
		case "denied", "timeout", "cancelled":
			return fmt.Errorf("vault %s stays closed: it wasn't approved", name)
		}
	}
	return fmt.Errorf("vault %s stays closed: %s", name, strings.TrimSpace(got.Message+" "+got.Result))
}
