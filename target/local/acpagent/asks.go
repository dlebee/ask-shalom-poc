package acpagent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/dlebee/ask-shalom-poc/acp"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// How much a conversation asks before it does something. Grok Build has what it calls Auto-review, its own default in a
// terminal: it checks each step itself, and blocks or asks about what looks dangerous. That is how they go on here too,
// unless the user picks otherwise for one. The owner's own rules for Grok Build count either way.

var canAsk = []string{session.AsksNever, session.AsksAlways}

func (p *Program) asksFile() string { return filepath.Join(p.dir, "asks.json") }

// asked is what the user picked, by conversation.
func (p *Program) asked() map[string]string {
	out := map[string]string{}
	if b, err := os.ReadFile(p.asksFile()); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func mode(asked map[string]string, id string) string {
	if m := asked[id]; slices.Contains(canAsk, m) {
		return m
	}
	return session.AsksNever
}

// settle has a conversation that was just opened check its steps itself, if it is to. One that can't, as when an
// administrator doesn't allow it, goes on asking.
func (p *Program) settle(ctx context.Context, c *acp.Conn, id, dir string) bool {
	return p.auto && mode(p.asked(), id) == session.AsksNever && c.Auto(ctx, id, dir) == nil
}

// reopen has a conversation ask again, when that was picked: it has to be closed for that. Between two turns.
func (p *Program) reopen(c *acp.Conn, k *conv) {
	p.mu.Lock()
	due := k.strict
	k.strict = false
	p.mu.Unlock()
	if !due {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), openWait)
	defer cancel()
	err := c.Close(ctx, k.id)
	if err == nil {
		_, err = c.Resume(ctx, k.id, k.cwd)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	k.auto = false
	if err != nil {
		k.on = nil // whoever needs it next opens it, and it asks then
	}
}

// SetAsks implements target.Asker: at once, or for one that is to ask more, once its turn is over.
func (c *client) SetAsks(ctx context.Context, name, to string) error {
	if !c.p.auto || !slices.Contains(canAsk, to) {
		return fmt.Errorf("a session of %s can't ask %q", c.p.name, to)
	}
	r, err := c.p.find(ctx, name)
	if err != nil {
		return err
	}
	c.p.mu.Lock()
	k := c.p.convs[r.id]
	var conn *acp.Conn
	if k != nil {
		conn = k.on
	}
	c.p.mu.Unlock()
	if conn != nil && to == session.AsksNever {
		if err := conn.Auto(ctx, r.id, r.cwd); err != nil {
			return c.p.say(err, r.cwd)
		}
	}
	c.p.mu.Lock()
	all := c.p.asked()
	all[r.id] = to
	if err := here.Keep(c.p.asksFile(), all); err != nil {
		c.p.mu.Unlock()
		return err
	}
	now := false
	if conn != nil {
		if to == session.AsksNever {
			k.auto, k.strict = true, false
		} else if k.auto {
			k.strict, now = true, !k.running
		}
	}
	c.p.mu.Unlock()
	if now {
		c.p.reopen(conn, k)
	}
	return nil
}
