package claude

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
	"github.com/dlebee/ask-shalom-poc/session"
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
	if r.Handover == session.HandedOver {
		return "", fmt.Errorf("Ask Shalom has %s. Give it back to Claude first", r.Name)
	}
	if err := c.c.free(&r); err != nil {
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
func (c *claude) carriers(host, what string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	self := map[string]bool{}
	for _, r := range c.rows {
		a, ok := about(filepath.Join(c.mods, r.id+".json"))
		if r.host == "" || !ok || a.ID != r.id || a.PID != r.pid || !a.can(what) || !c.alive(a.PID) {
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
	for _, box := range c.carriers(host, archives) {
		taken, err := c.request(ctx, box, archives, b, answers, nil)
		if !taken && err == nil {
			continue // that one isn't listening after all
		}
		return err
	}
	return errNoLink
}

const renames = "rename" // in aboutFile.Can, and <name>.rename

// Rename implements target.Renamer. The name is Claude Desktop's to keep, so it changes there too.
func (c *client) Rename(ctx context.Context, name, to string) (string, error) {
	if to = strings.Join(strings.Fields(to), " "); to == "" || len([]rune(to)) > 120 {
		return "", errors.New("give it a name of at most 120 letters")
	}
	r, err := c.c.find(ctx, name)
	if err != nil {
		return "", err
	}
	if r.host == "" {
		if ours, err := c.c.changeFork(r.id, func(x *record) { x.Title = to }); ours || err != nil {
			return strings.ReplaceAll(to, "/", "-"), err
		}
		return "", fmt.Errorf("%s isn't one of Claude Desktop's sessions, so it can't be renamed from here", r.Name)
	}
	b, _ := json.Marshal(map[string]string{"session": r.host, "title": to})
	for _, box := range c.c.carriers(r.host, renames) {
		taken, err := c.c.request(ctx, box, renames, b, answers, nil)
		if !taken && err == nil {
			continue
		}
		if err != nil {
			return "", err
		}
		for range 30 { // until Claude has written it down
			if rows, err := c.c.list(ctx); err == nil {
				for _, x := range rows {
					if x.id == r.id && x.Name != r.Name {
						return x.Name, nil
					}
				}
			}
			c.c.mu.Lock()
			c.c.at = time.Time{}
			c.c.mu.Unlock()
			time.Sleep(200 * time.Millisecond)
		}
		return r.Name, nil // the same name as before
	}
	return "", errors.New("Claude Desktop keeps the names, and Ask Shalom reaches it through its extension. Update that in Settings, then quit Claude and open a session there")
}

// request leaves <name>.<what> in a box, and waits for what becomes of it; not taken: nobody will do it any more. asks
// is called when it isn't done or refused at once, so the user is being asked.
func (c *claude) request(ctx context.Context, box, what string, b []byte, most time.Duration, asks func()) (taken bool, err error) {
	at := filepath.Join(box, fmt.Sprintf("%d", time.Now().UnixNano()))
	file := at + "." + what
	if err := os.MkdirAll(box, 0o700); err != nil {
		return false, err
	}
	if err := os.WriteFile(at+".part", b, 0o600); err != nil {
		return false, err
	}
	if err := os.Rename(at+".part", file); err != nil {
		return false, err
	}
	defer func() {
		c.mu.Lock()
		c.at = time.Time{}
		c.mu.Unlock()
	}()
	start, seen := time.Now(), time.Time{}
	for {
		if _, err := os.Stat(at + ".done"); err == nil {
			_ = os.Remove(at + ".done")
			return true, nil
		}
		if why := refusal(at + ".txt"); why != "" {
			return true, errors.New("Claude didn't do it: " + strings.TrimSuffix(why, "."))
		}
		if _, err := os.Stat(file); err != nil && seen.IsZero() {
			seen = time.Now()
		}
		if asks != nil && !seen.IsZero() && time.Since(seen) > 400*time.Millisecond {
			asks()
			asks = nil
		}
		if time.Since(start) > noticed && !taken {
			if os.Remove(file) == nil {
				return false, nil
			}
			taken = true
		}
		if time.Since(start) > most {
			return true, errors.New("Claude hasn't answered. It may be waiting for your yes there")
		}
		select {
		case <-ctx.Done():
			_ = os.Remove(file)
			return true, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
