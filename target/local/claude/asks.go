package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// How much a session asks before it does something, for those that Ask Shalom goes on with. As with the model, Claude
// Desktop's records stay its own: what the user picks here is in a file of the app's.

// howAsked is the user's choice here. It holds until another one is picked in Claude Desktop.
type howAsked struct {
	Mode string `json:"mode"`
	Over string `json:"over"` // what Claude Desktop had for it then
}

func (c *claude) asksFile() string { return filepath.Join(filepath.Dir(c.done), "asks.json") }

func (c *claude) asked() map[string]howAsked {
	out := map[string]howAsked{}
	if b, err := os.ReadFile(c.asksFile()); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// mode is how a session goes on, given what its record says; empty is as the owner's settings for Claude Code say.
func (c *claude) mode(id, recorded string) string {
	if a, ok := c.asked()[id]; ok && a.Over == recorded {
		return a.Mode
	}
	return modeOf(recorded)
}

// modeOf is Claude Code's own name for a mode. "Never ask" isn't taken over: that becomes auto, where Claude still looks
// at what it is about to do.
func modeOf(recorded string) string {
	switch recorded {
	case "bypassPermissions":
		return session.AsksNever
	case "default":
		return session.AsksAlways
	case session.AsksNever, session.AsksCommands, session.AsksAlways, "plan", "dontAsk":
		return recorded
	}
	return ""
}

// SetAsks changes how much a session asks: at once when it is at work, else from the next message.
func (c *client) SetAsks(ctx context.Context, name, mode string) error {
	if mode != session.AsksNever && mode != session.AsksCommands && mode != session.AsksAlways {
		return fmt.Errorf("a session can't ask %q", mode)
	}
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	if err := c.c.free(&r); err != nil {
		return err
	}
	if !r.ours && r.State != session.Asleep {
		return fmt.Errorf("%s is open in Claude: change it there, or take it over first", r.Name)
	}
	c.c.mu.Lock()
	var live func(string) error
	if t := c.c.turns[r.id]; t.atWork() && !t.left {
		live = t.run.asks
	}
	c.c.mu.Unlock()
	if live != nil { // not under the lock: it waits for Claude's answer
		if err := live(mode); err != nil && !errors.Is(err, errEnding) {
			return fmt.Errorf("%s didn't change that: %w", r.Name, err)
		}
	}
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	recorded := ""
	for _, x := range c.c.records() {
		if x.Claude == r.id {
			recorded = x.Mode
		}
	}
	all := c.c.asked()
	for s := range all {
		if s != r.id && c.c.paths[s] == "" { // its conversation is gone
			delete(all, s)
		}
	}
	all[r.id] = howAsked{Mode: mode, Over: recorded}
	c.c.at = c.c.at.Add(-stale) // list anew
	return here.Keep(c.c.asksFile(), all)
}
