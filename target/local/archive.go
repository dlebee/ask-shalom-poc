package local

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/target"
)

// Claude Desktop archives its sessions itself, with a tool that it gives to the sessions open in it. So an open one
// that has Ask Shalom Link is asked to use it, for itself or for any other: <name>.archive in its box names the
// session, <name>.done or <name>.refused is the answer. Desktop's own rules hold, and it may ask the owner first.

const archives = "archive" // what a link that can do this says in aboutFile.Can

const answers = 90 * time.Second // the owner may have to say yes in Claude

var errNoLink = errors.New("Claude Desktop archives its sessions itself, and Ask Shalom reaches it through its extension. Install or update that in Settings, next to This Mac, then open a session in Claude Desktop")

// Archive implements target.Archiver.
func (c *client) Archive(ctx context.Context, name string) (string, error) {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return "", err
	}
	if r.State == string(v1.SessionRunning) || r.State == string(v1.SessionNeedsYou) || r.ours {
		return "", fmt.Errorf("%s is still at work. Archive it when it is done", r.Name)
	}
	if r.host == "" {
		return "", target.ErrArchiveHere
	}
	return r.host, c.c.archive(ctx, r.host, true)
}

// Unarchive implements target.Archiver.
func (c *client) Unarchive(ctx context.Context, id string) error {
	return c.c.archive(ctx, id, false)
}

// carriers are the boxes of the sessions that can pass it on, that of the session itself last: archiving ends it.
func (c *claude) carriers(host string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	self := map[string]bool{}
	for _, r := range c.rows {
		a, ok := about(filepath.Join(c.mods, r.id+".json"))
		if r.host == "" || !ok || a.ID != r.id || a.PID != r.pid || a.Can != archives || !c.alive(a.PID) {
			continue
		}
		box := filepath.Join(c.mods, r.id+".in")
		self[box] = r.host == host
		out = append(out, box)
	}
	sort.SliceStable(out, func(i, j int) bool { return !self[out[i]] && self[out[j]] })
	return out
}

func (c *claude) archive(ctx context.Context, host string, away bool) error {
	if _, err := c.list(ctx); err != nil {
		return err
	}
	b, _ := json.Marshal(map[string]any{"session": host, "archive": away})
	for _, box := range c.carriers(host) {
		at := filepath.Join(box, fmt.Sprintf("%d", time.Now().UnixNano()))
		if err := os.MkdirAll(box, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(at+".part", b, 0o600); err != nil {
			return err
		}
		if err := os.Rename(at+".part", at+".archive"); err != nil {
			return err
		}
		taken, err := c.answered(ctx, at)
		if !taken {
			continue // that one isn't listening after all
		}
		c.mu.Lock()
		c.at = time.Time{}
		c.mu.Unlock()
		return err
	}
	return errNoLink
}

// answered waits for what became of the request; not taken: nobody will do it any more.
func (c *claude) answered(ctx context.Context, at string) (taken bool, err error) {
	start := time.Now()
	for {
		if _, err := os.Stat(at + ".done"); err == nil {
			_ = os.Remove(at + ".done")
			return true, nil
		}
		if why := refusal(at + ".txt"); why != "" {
			return true, errors.New("Claude didn't do it: " + strings.TrimSuffix(why, "."))
		}
		if time.Since(start) > noticed && !taken {
			if os.Remove(at+".archive") == nil {
				return false, nil
			}
			taken = true
		}
		if time.Since(start) > answers {
			return true, errors.New("Claude hasn't answered. It may be waiting for your yes there")
		}
		select {
		case <-ctx.Done():
			_ = os.Remove(at + ".archive")
			return true, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
