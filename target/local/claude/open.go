package claude

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"

	"github.com/dlebee/ask-shalom-poc/session"
)

// What Claude itself asks, above all whether something that auto mode stopped may go ahead, only the user can answer,
// and only in Claude: a mod has no say in it, and should have none. So Ask Shalom says what it is and opens it there.

var hostID = regexp.MustCompile(`^local_[0-9A-Za-z-]+$`)

// Open implements target.Window, with the link that Claude Desktop's own menu uses.
func (c *client) Open(ctx context.Context, name string) error {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	if !hostID.MatchString(r.host) {
		return fmt.Errorf("%s isn't one of Claude Desktop's sessions: it is open in a terminal", r.Name)
	}
	return c.c.show("claude://code/continue?session=" + r.host) // needs-input shows a list once it is answered
}

func show(url string) error {
	if err := exec.Command("open", url).Run(); err != nil {
		return errors.New("Claude couldn't be opened")
	}
	return nil
}

// question is what an open session waits for, as far as its conversation tells.
func question(msgs []session.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		switch m := msgs[i]; {
		case m.Role == session.RoleBlocked:
			return "Auto mode stopped something, and Claude asks if it may go ahead this once."
		case m.Role == session.RoleTool && len(m.Text) > len(asksUser) && m.Text[:len(asksUser)] == asksUser:
			return m.Text[len(asksUser):]
		case m.Role == session.RoleTool:
			return "Claude asks for your permission."
		case m.Role == session.RoleYou:
			return "Claude is asking you something."
		}
	}
	return "Claude is asking you something."
}

const asksUser = "AskUserQuestion: "
