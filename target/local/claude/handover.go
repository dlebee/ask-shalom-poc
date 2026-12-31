package claude

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
)

// A session that is open in Claude Desktop can become Ask Shalom's: it asks for it, and the user says yes in Claude.
// Only the link writes <session id>.shalom, after that yes, and ends Claude's process for it. While the file is there
// Ask Shalom goes on with the session as with one that nobody has open (wake.go), and Claude takes no words for it.
// It stays in Claude's list, with everything said here. Without the file it is Claude's again.

const handsOver = "handover" // what a link that can do this says in aboutFile.Can

const decides = 5 * time.Minute // for the user, in Claude

func (c *claude) marker(id string) string  { return filepath.Join(c.mods, id+".shalom") }
func (c *claude) runFile(id string) string { return filepath.Join(c.mods, id+".run") }

// taken: the user gave this session to Ask Shalom.
func (c *claude) taken(id string) bool {
	if id == "" || c.mods == "" {
		return false
	}
	_, err := os.Stat(c.marker(id))
	return err == nil
}

// working tells the link that Ask Shalom is at work on a session it was given, so it isn't taken back just then.
func (c *claude) working(id string, pid int) {
	if c.mods == "" {
		return
	}
	if pid == 0 {
		_ = os.Remove(c.runFile(id))
		return
	}
	_ = os.MkdirAll(c.mods, 0o700)
	_ = os.WriteFile(c.runFile(id), []byte(strconv.Itoa(pid)), 0o600)
}

// leftRunning: this is a Claude Code that Ask Shalom started for the session, but not since the app was opened. It finishes
// what it is doing, and nobody else may go on with the session until then.
func (c *claude) leftRunning(id string, pid int) bool {
	b, err := os.ReadFile(c.runFile(id))
	return err == nil && pid != 0 && strings.TrimSpace(string(b)) == strconv.Itoa(pid)
}

// can says whether the link in a session does more than take messages.
func (a aboutFile) can(what string) bool {
	for _, x := range strings.Fields(a.Can) {
		if x == what {
			return true
		}
	}
	return false
}

// handover is what can be done with a session.
func (c *claude) handover(r row) string {
	if !hostID.MatchString(r.host) {
		if r.Owner == session.InTerminal {
			return session.CanHandOver // fromTerminal
		}
		return ""
	}
	if c.taken(r.id) {
		return session.HandedOver
	}
	if a, ok := about(filepath.Join(c.mods, r.id+".json")); ok && r.pid != 0 && a.ID == r.id && a.PID == r.pid && a.can(handsOver) {
		return session.CanHandOver
	}
	return ""
}

// owner is who has a session now. Ask Shalom does too while it works on one that is closed in Claude, and always has those it
// started itself, unless they are open somewhere else.
func (c *claude) owner(r row) string {
	switch {
	case c.taken(r.id) && hostID.MatchString(r.host), r.ours, r.console, r.own && r.State == session.Asleep:
		return session.InShalom
	case r.State == session.Asleep:
		return ""
	case hostID.MatchString(r.host):
		return session.InDesktop
	}
	if c.inTerminal(r.pid) {
		return session.InTerminal
	}
	return session.InOther
}

// TakeOver implements target.Handover. It is there once the user has said yes in Claude, which is opened for that.
func (c *client) TakeOver(ctx context.Context, name string) error {
	c.c.fresh() // what it does this very moment counts
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	switch {
	case r.Handover == session.HandedOver:
		return nil
	case r.Handover != session.CanHandOver:
		return fmt.Errorf("%s can't be taken over: that needs a session that is open in a terminal, or in Claude Desktop, started since the extension was updated", r.Name)
	case r.State == string(v1.SessionNeedsYou):
		return fmt.Errorf("%s is asking you something. Answer that where it is open first", r.Name)
	case r.State == string(v1.SessionRunning):
		return fmt.Errorf("%s is still working. Take it over once it is done", r.Name)
	}
	if r.Owner == session.InTerminal {
		return c.c.fromTerminal(r)
	}
	taken, err := c.c.request(ctx, c.c.box(r), handsOver, nil, decides, func() { _ = c.c.show("claude://code/continue?session=" + r.host) })
	if err == nil && !taken {
		err = errors.New("Claude isn't listening. Open the session there and try again")
	}
	return err
}

// GiveBack implements target.Handover.
func (c *client) GiveBack(ctx context.Context, name string) error {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	if r.Handover != session.HandedOver {
		return nil
	}
	if err := c.c.free(&r); err != nil {
		return err
	}
	c.c.settle(r.id)
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	if c.c.turns[r.id].atWork() {
		return fmt.Errorf("%s is still at work here. Give it back once it is done", r.Name)
	}
	delete(c.c.turns, r.id)
	c.c.at = time.Time{}
	c.c.working(r.id, 0)
	return os.Remove(c.c.marker(r.id))
}
