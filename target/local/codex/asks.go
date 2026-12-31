package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// How much a session asks before it does something. Codex can have a reviewer of its own look at each step that goes beyond
// its sandbox, which lets it through or stops it. Sessions started here go on like that, unless the owner's settings for
// Codex already have it never ask. Others keep what they have, until the user picks something for one. Codex keeps that with
// the session, so it holds in the ChatGPT app too, and what is changed there holds here.

var canAsk = []string{session.AsksNever, session.AsksAlways}

// howAsked is what is known of a session.
type howAsked struct {
	Mode string `json:"mode"`
	Due  bool   `json:"due,omitempty"` // Codex isn't told yet: that goes with the next message
}

// rights are what Codex says a session may do.
type rights struct {
	Policy   json.RawMessage `json:"approvalPolicy"` // a word, or an object
	Reviewer string          `json:"approvalsReviewer"`
	Sandbox  json.RawMessage `json:"sandbox"`
}

func (r rights) mode() string {
	auto := r.Reviewer == "auto_review" || r.Reviewer == "guardian_subagent"
	var box struct{ Type string }
	_ = json.Unmarshal(r.Sandbox, &box)
	switch string(r.Policy) {
	case `"on-request"`:
		if auto {
			return session.AsksNever
		}
	case `"untrusted"`:
		if !auto {
			return session.AsksAlways
		}
	case `"never"`:
		if box.Type != "dangerFullAccess" {
			return "dontAsk"
		}
	}
	return session.AsksAsSet
}

// change is what to tell Codex for a mode. A sandbox that lets it write in its folder stays as it is, with what the owner
// added to it; else it becomes the plain one of that kind.
func change(mode string, box json.RawMessage) map[string]any {
	var now struct{ Type string }
	if _ = json.Unmarshal(box, &now); now.Type != "workspaceWrite" {
		box = json.RawMessage(`{"type":"workspaceWrite","writableRoots":[],"networkAccess":false,"excludeTmpdirEnvVar":false,"excludeSlashTmp":false}`)
	}
	p := map[string]any{"approvalPolicy": "on-request", "approvalsReviewer": "auto_review", "sandboxPolicy": box}
	if mode == session.AsksAlways {
		p["approvalPolicy"], p["approvalsReviewer"] = "untrusted", "user"
	}
	return p
}

func (c *codex) asksFile() string { return filepath.Join(filepath.Dir(c.pics), "asks.json") }

// modes are kept by session. c.mu is held.
func (c *codex) modes() map[string]howAsked {
	if c.asksOf == nil {
		c.asksOf = map[string]howAsked{}
		if b, err := os.ReadFile(c.asksFile()); err == nil {
			_ = json.Unmarshal(b, &c.asksOf)
		}
	}
	return c.asksOf
}

// setMode notes one. c.mu is held.
func (c *codex) setMode(id string, h howAsked) error {
	all := c.modes()
	if all[id] == h {
		return nil
	}
	all[id] = h
	c.stale()
	return here.Keep(c.asksFile(), all)
}

// has takes in what Codex says a session may do. What the user picked and Codex doesn't know yet stays. c.mu is held.
func (c *codex) has(id string, r rights) {
	if len(r.Policy) == 0 {
		return
	}
	c.of(id).box = r.Sandbox
	if h := c.modes()[id]; !h.Due {
		_ = c.setMode(id, howAsked{Mode: r.mode()})
	}
}

// reviews says whether Codex may check its steps itself: an administrator can forbid it.
func (c *codex) reviews(ctx context.Context) error {
	var got struct {
		Requirements *struct {
			Reviewers []string `json:"allowedApprovalsReviewers"`
		}
	}
	if err := c.ask(ctx, "configRequirements/read", map[string]any{}, &got); err != nil {
		return err
	}
	if r := got.Requirements; r != nil && r.Reviewers != nil && !slices.Contains(r.Reviewers, "auto_review") {
		return errors.New("your organization doesn't let ChatGPT check its steps itself, so it goes on asking")
	}
	return nil
}

// SetAsks implements target.Asker: at once when it is at work here, else from the next message.
func (c *client) SetAsks(ctx context.Context, name, to string) error {
	if !slices.Contains(canAsk, to) {
		return fmt.Errorf("a session of ChatGPT can't ask %q", to)
	}
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	if r.Owner == session.InCodex {
		return fmt.Errorf("%s is open in ChatGPT: change it there", r.Name)
	}
	if to == session.AsksNever {
		if err := c.c.reviews(ctx); err != nil {
			return err
		}
	}
	c.c.mu.Lock()
	l := c.c.of(r.id)
	c.c.mu.Unlock()
	l.op.Lock() // not while a message is on its way
	defer l.op.Unlock()
	c.c.mu.Lock()
	err = c.c.setMode(r.id, howAsked{to, true})
	p, turn, busy := change(to, l.box), l.turn, l.atWork()
	c.c.mu.Unlock()
	if err != nil || !busy {
		return err
	}
	p["threadId"] = r.id
	if err := c.c.ask(ctx, "thread/settings/update", p, nil); err != nil {
		return fmt.Errorf("it counts from your next message: %w", err)
	}
	c.c.mu.Lock()
	err = c.c.setMode(r.id, howAsked{Mode: to})
	c.c.mu.Unlock()
	if err != nil || turn == "" {
		return err
	}
	// The turn that goes on has its own reviewer.
	if err := c.c.ask(ctx, "turn/settings/update", map[string]any{"threadId": r.id, "turnId": turn, "approvalsReviewer": p["approvalsReviewer"]}, nil); err != nil {
		c.c.mu.Lock()
		done := l.turn != turn
		c.c.mu.Unlock()
		if !done {
			return fmt.Errorf("it counts from your next message: %w", err)
		}
	}
	return nil
}
