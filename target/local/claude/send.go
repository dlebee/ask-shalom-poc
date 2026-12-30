package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/pictures"
	"github.com/dlebee/ask-shalom-poc/session"
)

// A Claude session takes words from outside through Ask Shalom Link (link.go), a Claude Code plugin loaded in
// that session, or in one that passes texts on to the others. It keeps <session id>.json about itself in modDir while it is open, and takes the texts put
// in <session id>.in there as *.txt, each once, in the order of their names; *.now.txt also while it is at work. The answer is read from the
// session's own conversation.

// What is put before the words, so the session knows they weren't typed into it: by the voice extension, and by
// Ask Shalom Link (link.go).
const (
	heard   = "Heard by voice through Ask Shalom: "
	written = "From the user, through Ask Shalom: "
)

// CantReceive is the note on a session that is open in Claude, without the mod.
const CantReceive = "Open in Claude: write to it there"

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
	why  string    // the reason, when the mod gave one
}

const arrives = 20 * time.Second // the mod looks for texts more than once a second; this long idle and they are lost

const noticed = 5 * time.Second // the app has seen a failure by then

// refusal is why the mod didn't deliver a text: it puts that where the text was, and never tries again.
func refusal(file string) string {
	at := strings.TrimSuffix(file, ".txt") + ".refused"
	b, err := os.ReadFile(at)
	if err != nil {
		return ""
	}
	_ = os.Remove(at)
	why, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	if why == "" {
		why = "Claude didn't take it"
	}
	return why
}

// box is where a session's texts are put, "" when it can't receive. Either it has the mod itself, or another
// session has it and passes texts on through Claude Desktop (isApp); that one's file then names both.
func (c *claude) box(r row) string {
	if a, ok := about(filepath.Join(c.mods, r.id+".json")); ok && a.ID == r.id && a.PID == r.pid {
		return filepath.Join(c.mods, r.id+".in")
	}
	files, _ := filepath.Glob(filepath.Join(c.mods, "local_*.json"))
	for _, f := range files {
		a, ok := about(f)
		if ok && a.IsApp && a.SessionPID != 0 && a.SessionPID == r.pid && f == filepath.Join(c.mods, a.ID+".json") && c.alive(a.PID) {
			return filepath.Join(c.mods, a.ID+".in")
		}
	}
	return ""
}

// aboutFile is what the mod writes about a session.
type aboutFile struct {
	ID         string `json:"id"`  // Claude's, or with IsApp Claude Desktop's
	PID        int    `json:"pid"` // of the session that has the mod
	IsApp      bool   `json:"isApp"`
	Can        string `json:"can"`        // more than messages: archives
	SessionPID int    `json:"sessionPid"` // with IsApp: of the session texts are passed on to
}

func about(file string) (a aboutFile, ok bool) {
	for range 3 { // the mod may be writing it just now
		b, err := os.ReadFile(file)
		if err != nil {
			return a, false
		}
		if json.Unmarshal(b, &a) == nil {
			return a, true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return a, false
}

func alive(pid int) bool { return pid > 0 && syscall.Kill(pid, 0) == nil }

// Send gives a session the user's words, at its next step when it is at work.
func (c *client) Send(ctx context.Context, name, text string) error {
	return c.send(ctx, name, text, false)
}

// SendLater implements target.Later: they wait until it is done with what it is doing.
func (c *client) SendLater(ctx context.Context, name, text string) error {
	return c.send(ctx, name, text, true)
}

// given is a text that a session has taken, until it is in the conversation.
type given struct {
	session.Sent
	at   time.Time
	file string // where a session that is open in Claude finds it
}

// onTheirWay are the texts given to a session that aren't in its conversation yet. Those of a session that has stopped
// long ago won't get there any more. c.mu is held.
func (c *claude) onTheirWay(id, state string, msgs []session.Message) []session.Sent {
	var out []session.Sent
	c.given[id] = slices.DeleteFunc(c.given[id], func(g given) bool {
		over := state != string(v1.SessionRunning) && state != string(v1.SessionNeedsYou) && c.now().Sub(g.at) > arrives
		if over || asked(msgs, sent{text: g.Text, at: g.at}) >= 0 {
			if g.file != "" {
				_ = os.Remove(g.file) // it must not arrive much later, when nobody expects it
			}
			return true
		}
		out = append(out, g.Sent)
		return false
	})
	return out
}

func (c *client) send(ctx context.Context, name, text string, later bool) error {
	id, err := c.sendTo(ctx, name, text, later)
	if err == nil && id != "" {
		c.c.mu.Lock()
		defer c.c.mu.Unlock()
		c.c.given[id] = append(c.c.given[id], given{Sent: session.Sent{Text: strings.TrimSpace(text), Later: later}, at: c.c.now(), file: c.c.sent[id].file})
	}
	return err
}

// SendNow implements target.Later. One that it has come to meanwhile is as good.
func (c *client) SendNow(ctx context.Context, name, text string) error {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	all := c.c.given[r.id]
	i := slices.IndexFunc(all, func(g given) bool { return g.Later && g.Text == text })
	if i < 0 {
		return nil
	}
	if at := all[i].file; at != "" {
		soon := strings.TrimSuffix(at, ".txt") + ".now.txt"
		if os.Rename(at, soon) != nil {
			return fmt.Errorf("%s has it already, and reads it once it is done. To send it earlier next time, update the extension in Settings", r.Name)
		}
		if s, ok := c.c.sent[r.id]; ok && s.file == at {
			s.file = soon
			c.c.sent[r.id] = s
		}
		all[i].file = soon
	} else if t := c.c.turns[r.id]; t.atWork() && t.run.sooner != nil {
		words, _ := pictures.Attach(c.c.pictures(), text)
		if err := t.run.sooner(words); err != nil {
			return fmt.Errorf("not sent earlier: %w", err)
		}
	}
	all[i].Later = false
	return nil
}

// sendTo returns the session that has it now, "" when the text was the answer to its question.
func (c *client) sendTo(ctx context.Context, name, text string, later bool) (string, error) {
	c.c.mu.Lock()
	c.c.at = time.Time{} // it may have been opened just now
	c.c.mu.Unlock()
	r, err := c.c.find(ctx, name)
	if err != nil {
		return "", err
	}
	if err := c.c.free(&r); err != nil {
		return "", fmt.Errorf("not sent: %w", err)
	}
	if r.State == string(v1.SessionNeedsYou) && r.AskThere {
		return "", fmt.Errorf("not sent: %s is asking you something. Answer it in Claude first", r.Name)
	}
	c.c.mu.Lock()
	lost := !c.c.turns[r.id].atWork() && c.c.leftRunning(r.id, r.pid)
	c.c.mu.Unlock()
	if lost {
		return "", fmt.Errorf("not sent: %s is still busy with what it got before Ask Shalom was restarted. Send it again once that is done", r.Name)
	}
	if r.ours || r.State == session.Asleep {
		if text = strings.TrimSpace(text); text == "" {
			return "", errors.New("nothing to send")
		}
		if r.State == string(v1.SessionNeedsYou) {
			return "", c.c.answer(r, false, text)
		}
		return r.id, c.c.wake(r, text, later)
	}
	box := c.c.box(r)
	if box == "" {
		if r.Handover == session.CanHandOver {
			return "", fmt.Errorf("not sent: %s is open in a terminal. Take it over to go on with it here", r.Name)
		}
		if LinkState(ClaudeDir()) == LinkMissing {
			return "", fmt.Errorf("not sent: %s is open in Claude right now. To write to open sessions from here, install the extension in Settings, next to This Mac", r.Name)
		}
		return "", fmt.Errorf("not sent: %s is open in Claude since before the extension was installed. It takes messages once Claude has started it again: quit Claude and open it", r.Name)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errors.New("nothing to send")
	}
	kind := ".now.txt"
	if later {
		kind = ".txt" // all that extensions before 0.4 know
	}
	file, err := put(box, kind, c.c.now(), text)
	if err != nil {
		return "", fmt.Errorf("not sent to %s: %w", r.Name, err)
	}
	c.c.mu.Lock()
	c.c.sent[r.id] = sent{text: text, at: c.c.now(), busy: c.c.now(), file: file}
	c.c.at = time.Time{} // it is running from now on
	c.c.mu.Unlock()
	return r.id, nil
}

// put leaves text in a box in one step, so it is never read half written.
func put(box, kind string, at time.Time, text string) (string, error) {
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
	file := filepath.Join(box, fmt.Sprintf("%d%s", at.UnixNano(), kind))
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
	r.Handover = c.handover(*r)
	defer func() {
		r.Owner = c.owner(*r)
		if r.Handover == "" {
			r.Handover = c.handover(*r)
		}
	}()
	if pid := c.console(r.id); pid != 0 {
		if r.console, r.Console = true, true; r.State == session.Asleep { // just starting
			r.State = string(v1.SessionIdle)
		}
		if r.State == string(v1.SessionNeedsYou) {
			r.Ask, r.AskThere = c.askedThere(r.id), true
		}
		return
	}
	t := c.turns[r.id]
	if t.atWork() && !t.left {
		if r.ours, r.State = true, string(v1.SessionRunning); len(t.asks) > 0 {
			r.State, r.Ask = string(v1.SessionNeedsYou), t.asks[0].text
		}
		return
	} else if r.State == session.Asleep {
		if t == nil || t.left {
			if r.Handover == session.HandedOver {
				r.ours, r.State = true, string(v1.SessionIdle)
			}
			return
		}
		r.ours, r.State = true, string(v1.SessionIdle) // it has just answered
		if t.why != "" {
			r.State, r.Note = string(v1.SessionFailed), t.why
		}
		return
	}
	if !t.atWork() {
		delete(c.turns, r.id) // opened in Claude since
	}
	if c.leftRunning(r.id, r.pid) { // and the line to it is lost
		r.ours = true
		return
	}
	if c.box(*r) == "" {
		r.Note = CantReceive
	}
	if r.State == string(v1.SessionNeedsYou) {
		r.Ask, r.AskThere = c.askedThere(r.id), true
	}
	s, ok := c.sent[r.id]
	if !ok {
		return
	}
	if why := refusal(s.file); why != "" && s.lost.IsZero() {
		s.lost, s.why = c.now(), why
		c.sent[r.id] = s
	}
	if s.why != "" && c.now().Sub(s.lost) <= noticed { // whatever it is doing, it isn't about these words
		r.State, r.Note = string(v1.SessionFailed), "Not delivered: "+s.why
		return
	}
	if r.State != string(v1.SessionIdle) {
		if !s.lost.IsZero() {
			delete(c.sent, r.id)
			return
		}
		s.busy = c.now()
		c.sent[r.id] = s
		return
	}
	chat, err := c.talk.read(transcript(c.home, r.id))
	switch now := c.now(); {
	case !s.lost.IsZero():
		if now.Sub(s.lost) > noticed {
			delete(c.sent, r.id)
			return
		}
		r.State = string(v1.SessionFailed)
		return
	case err == nil && answered(chat.Messages, s):
		delete(c.sent, r.id)
		return
	case now.Sub(s.busy) > arrives:
		// It must not arrive much later, when nobody expects it.
		_ = os.Remove(s.file)
		if err == nil && asked(chat.Messages, s) >= 0 { // it did arrive; there were no words in answer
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

// askedThere is what a session asks in its own program.
func (c *claude) askedThere(id string) string {
	chat, err := c.talk.read(transcript(c.home, id))
	if err != nil {
		return question(nil)
	}
	return question(chat.Messages)
}

// asked is where the text is in the conversation, -1 when it hasn't arrived.
func asked(msgs []session.Message, s sent) int {
	for i := len(msgs) - 1; i >= 0; i-- {
		if at, err := time.Parse(time.RFC3339, msgs[i].At); err == nil && at.Before(s.at.Add(-time.Second)) {
			return -1
		}
		if msgs[i].Role == session.RoleYou && msgs[i].Text == s.text {
			return i
		}
	}
	return -1
}

// answered: the text has arrived, and the agent has spoken since.
func answered(msgs []session.Message, s sent) bool {
	i := asked(msgs, s)
	return i >= 0 && i < len(msgs)-1 && msgs[len(msgs)-1].Role == session.RoleAgent
}
