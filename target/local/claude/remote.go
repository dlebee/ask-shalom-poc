package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// Claude's sessions find each other across the user's computers when both are connected to Remote Control. That also puts a
// session within reach of claude.ai and the Claude app, through Anthropic's servers, so the user picks it for each one.
// See https://code.claude.com/docs/en/cross-session-messaging and /remote-control. The request is the one of the Agent SDK's
// enableRemoteControl.

// reached is a session the user picked that for.
type reached struct {
	Session string `json:"session,omitempty"` // what it is called there, to be the same one the next time
	Why     string `json:"why,omitempty"`     // it couldn't be connected the last time
}

func (c *claude) remoteFile() string { return filepath.Join(filepath.Dir(c.done), "remote.json") }

func (c *claude) remotes() map[string]reached {
	out := map[string]reached{}
	if b, err := os.ReadFile(c.remoteFile()); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// remoteOf is that choice for a session, and where what comes of it goes.
func (c *claude) remoteOf(id string) *remoteJob {
	r, on := c.remotes()[id]
	if !on {
		return nil
	}
	return &remoteJob{again: r.Session, came: func(at string, err error) { c.remoteCame(id, at, err) }}
}

type remoteJob struct {
	again string
	came  func(at string, err error)
}

func (c *claude) remoteCame(id, at string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	all := c.remotes()
	r, on := all[id]
	if !on {
		return
	}
	if r.Why = ""; err != nil {
		r.Why = err.Error()
	} else if at != "" {
		r.Session = at
	}
	all[id], c.at = r, c.at.Add(-stale)
	_ = here.Keep(c.remoteFile(), all)
}

// SetRemote implements target.Remoter: at once when it is at work, else from the next message.
func (c *client) SetRemote(ctx context.Context, name string, on bool) error {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	if err := c.c.free(&r); err != nil {
		return err
	}
	if !r.ours && r.State != session.Asleep {
		return fmt.Errorf("%s is open in Claude: write /remote-control there, or take it over first", r.Name)
	}
	c.c.mu.Lock()
	var live func(bool, string, string) (string, error)
	if t := c.c.turns[r.id]; t.atWork() && !t.left {
		live = t.run.remote
	}
	all := c.c.remotes()
	now := all[r.id]
	c.c.mu.Unlock()
	if live != nil { // not under the lock: it waits for Claude's answer
		at, err := live(on, r.Name, now.Session)
		if err != nil && !errors.Is(err, errEnding) {
			return fmt.Errorf("%s couldn't be %s: %w", r.Name, map[bool]string{true: "connected", false: "disconnected"}[on], err)
		}
		if now.Why = ""; at != "" {
			now.Session = at
		}
	}
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	all = c.c.remotes()
	for s := range all {
		if s != r.id && c.c.paths[s] == "" { // its conversation is gone
			delete(all, s)
		}
	}
	if delete(all, r.id); on {
		all[r.id] = now
	}
	c.c.at = c.c.at.Add(-stale) // list anew
	return here.Keep(c.c.remoteFile(), all)
}

const remoteAsk = "remote_control"

// remote connects it, as the session it was there before if that is still known, or disconnects it. While it is connected it stays
// for a while after its answers, as others can write to it.
func (h *host) remote(on bool, name, again string) (string, error) {
	return h.connected(h.post(remoteWhat(on, name, again)), on, name, again)
}

func remoteWhat(on bool, name, again string) map[string]any {
	what := map[string]any{"subtype": remoteAsk, "enabled": on}
	if on {
		what["name"], what["keep_session_on_exit"] = name, true
		if again != "" {
			what["reattach_session_id"] = again
		}
	}
	return what
}

func (h *host) connected(answer func() (string, error), on bool, name, again string) (string, error) {
	at, err := answer()
	if err != nil && on && again != "" && !errors.Is(err, errEnding) { // that one may be gone
		return h.remote(true, name, "")
	}
	h.mu.Lock()
	h.reached = on && err == nil
	end := !h.reached && h.idle && !h.closed && !h.past
	h.mu.Unlock()
	if end {
		h.over()
	}
	return at, err
}

// settle ends one that only stays for other computers, as something else is about to go on with it.
func (c *claude) settle(id string) {
	c.mu.Lock()
	t := c.turns[id]
	c.mu.Unlock()
	if !t.atWork() || t.run.settle == nil || !t.run.settle() {
		return
	}
	for end := time.Now().Add(ending); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		c.mu.Lock()
		over := !t.atWork()
		c.mu.Unlock()
		if over {
			return
		}
	}
}

// settle has it not stay for other computers, and says whether it ends by that. What it is called there stays, for the next time.
func (h *host) settle() bool {
	h.mu.Lock()
	was := h.reached && h.idle && !h.past
	h.reached = false
	h.mu.Unlock()
	if was {
		h.over()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return was && h.closed
}
