package local

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
)

// A Claude session takes words from outside through the Ask Shalom mod, a Claude Code plugin loaded in
// that session. It keeps <session id>.json about itself in modDir while it is open, and takes the texts put
// in <session id>.in there as *.txt, each once, in the order of their names. The answer is read from the
// session's own conversation.

// heard is what the mod puts before the words, so the session knows they weren't typed into it.
const heard = "Heard by voice through Ask Shalom: "

// CantReceive is the note on a session without the mod.
const CantReceive = "Can't receive messages yet"

func modDir(home string) string {
	if d := os.Getenv("ASK_SHALOM_DIR"); d != "" {
		return filepath.Join(d, "claude")
	}
	return filepath.Join(home, ".shalom", "claude")
}

// sent is one text on its way through a session.
type sent struct {
	text string
	at   time.Time
	busy time.Time // when the session was last seen at work, or was given the text
	file string    // where it waits to be taken
	lost time.Time // when it was given up
}

const arrives = 20 * time.Second // the mod looks for texts more than once a second; this long idle and they are lost

// receives: the session has the mod, and it is this session's, not one that was left behind.
func (c *claude) receives(r row) bool {
	for range 3 { // the mod may be writing it just now
		b, err := os.ReadFile(filepath.Join(c.mods, r.id+".json"))
		if err != nil {
			return false
		}
		var about struct {
			ID  string `json:"id"`
			PID int    `json:"pid"`
		}
		if json.Unmarshal(b, &about) == nil {
			return about.ID == r.id && about.PID == r.pid
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func (c *client) Send(ctx context.Context, name, text string) error {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	if r.State == string(v1.SessionNeedsYou) {
		return fmt.Errorf("not sent: %s is asking you something. Answer it in Claude first", r.Name)
	}
	if !c.c.receives(r) {
		return fmt.Errorf("not sent: %s can't receive messages yet. It needs the Ask Shalom mod: load it in that session in Claude, then try again", r.Name)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("nothing to send")
	}
	file, err := put(filepath.Join(c.c.mods, r.id+".in"), c.c.now(), text)
	if err != nil {
		return fmt.Errorf("not sent to %s: %w", r.Name, err)
	}
	c.c.mu.Lock()
	c.c.sent[r.id] = sent{text: text, at: c.c.now(), busy: c.c.now(), file: file}
	c.c.at = time.Time{} // it is running from now on
	c.c.mu.Unlock()
	return nil
}

// put leaves text in a box in one step, so it is never read half written.
func put(box string, at time.Time, text string) (string, error) {
	if err := os.MkdirAll(box, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(box, "new-*") // private to the owner
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(text)
	if e := f.Close(); err == nil {
		err = e
	}
	file := filepath.Join(box, fmt.Sprintf("%d.txt", at.UnixNano()))
	if err == nil {
		err = os.Rename(f.Name(), file)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return file, err
}

// waiting sets what the list can't say: whether a session can receive, and that it is running while words
// given to it wait for their turn, so its answer to something earlier isn't taken for the answer to them.
func (c *claude) waiting(r *row) {
	if !c.receives(*r) {
		r.Note = CantReceive
	}
	if r.State == string(v1.SessionNeedsYou) {
		r.Ask = "It is asking you something. Answer it in Claude."
	}
	s, ok := c.sent[r.id]
	if !ok {
		return
	}
	if r.State != string(v1.SessionIdle) {
		s.busy = c.now()
		c.sent[r.id] = s
		return
	}
	chat, err := c.talk.read(transcript(c.home, r.id))
	switch now := c.now(); {
	case !s.lost.IsZero():
		if now.Sub(s.lost) > 5*time.Second { // long enough for the app to have seen it
			delete(c.sent, r.id)
			return
		}
		r.State = string(v1.SessionFailed)
		return
	case err == nil && answered(chat.Messages, s):
		delete(c.sent, r.id)
		return
	case now.Sub(s.busy) > arrives:
		// Never taken: it must not arrive much later, when nobody expects it.
		if os.Remove(s.file) != nil {
			delete(c.sent, r.id)
			return
		}
		s.lost = now
		c.sent[r.id] = s
		r.State = string(v1.SessionFailed)
		return
	}
	r.State = string(v1.SessionRunning)
}

// answered: the text is in the conversation, and the agent has spoken since.
func answered(msgs []session.Message, s sent) bool {
	for i := len(msgs) - 1; i >= 0; i-- {
		if at, err := time.Parse(time.RFC3339, msgs[i].At); err == nil && at.Before(s.at.Add(-time.Second)) {
			return false
		}
		if msgs[i].Role == session.RoleYou && msgs[i].Text == s.text {
			return i < len(msgs)-1 && msgs[len(msgs)-1].Role == session.RoleAgent
		}
	}
	return false
}
