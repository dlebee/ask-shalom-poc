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
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

// Forks that sessions start through Ask Shalom (~/.shalom/fork). Claude Desktop has a tool for that, which a session outside it
// doesn't get. A fork begins with the conversation so far and works by itself. Claude Desktop doesn't know it, so there is a
// record of it here, of the same kind: with that it is shown, continued and answered like any other.

const (
	forkIDs   = "shalom_" // what ids of our records begin with
	mostForks = 8         // at work at the same time
	mostTold  = 6000      // of a fork's last words, for the session it is from
)

func (c *claude) forksFile() string { return filepath.Join(filepath.Dir(c.done), "forks.json") }

// forks are our records. c.mu is held, here and in keepForks.
func (c *claude) forks() (out []record) {
	b, err := os.ReadFile(c.forksFile())
	if err != nil || json.Unmarshal(b, &out) != nil {
		return nil
	}
	return out
}

func (c *claude) keepForks(all []record) error {
	var out []record
	for _, r := range all {
		if c.now().Sub(time.UnixMilli(r.ActiveAt)) < keepFor {
			out = append(out, r)
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.forksFile()), 0o700); err != nil {
		return err
	}
	tmp := c.forksFile() + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.forksFile())
}

// changeFork changes our record of a session, and says whether there is one.
func (c *claude) changeFork(id string, f func(*record)) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	all := c.forks()
	for i := range all {
		if all[i].Claude == id {
			f(&all[i])
			c.at = time.Time{}
			return true, c.keepForks(all)
		}
	}
	return false, nil
}

// Fork implements target.Forker.
func (c *client) Fork(ctx context.Context, id, name, task string) (string, error) {
	if name, task = strings.Join(strings.Fields(strings.ReplaceAll(name, "/", "-")), " "), strings.TrimSpace(task); name == "" || task == "" || len([]rune(name)) > 120 {
		return "", errors.New("a fork needs a short name and a task")
	}
	rows, err := c.c.list(ctx)
	if err != nil {
		return "", err
	}
	var from row
	for _, r := range rows {
		if r.id == id {
			from = r
		}
		if r.Name == name {
			return "", fmt.Errorf("there is a session called %q already: give this one another name", name)
		}
	}
	if from.id == "" || id == "" {
		return "", errors.New("Ask Shalom doesn't show the session this comes from")
	}
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	all, busy := c.c.forks(), 0
	for _, r := range all {
		if c.c.turns[r.Claude].atWork() {
			busy++
		}
	}
	if busy >= mostForks {
		return "", fmt.Errorf("%d forks are at work already. Wait until one is done", busy)
	}
	var up record
	for _, r := range c.c.records() {
		if r.Claude == id {
			up = r
		}
	}
	n, mode := newID(), c.c.mode(id, up.Mode)
	rec := record{ID: forkIDs + n, Claude: n, Title: name, CWD: from.cwd, ActiveAt: c.c.now().UnixMilli(), Model: from.model, Effort: from.effort, Mode: mode, Allowed: up.Allowed}
	rec.Spawned.From, rec.Spawned.Wake = up.ID, true
	if err := c.c.keepForks(append(all, rec)); err != nil {
		return "", err
	}
	text := fmt.Sprintf("You are the forked session “%s” now. All before this is the conversation you were forked from; that session goes on without you and wrote this task for you. Do this and nothing else of what was going on there:\n\n%s\n\nWhen you are done, end with a short report: that session gets your last words.", name, task)
	if err := c.c.launch(row{id: n, Session: session.Session{Name: name}}, job{id: id, fork: n, name: name, dir: from.cwd, model: from.model, effort: from.effort, text: text, mode: mode, folders: up.folders()}, func(err error) { c.report(id, n, name, err) }); err != nil {
		_ = c.c.keepForks(all)
		return "", err
	}
	return name, nil
}

// owed gives the reports of forks that got done while the app wasn't open: they go on without it. c.mu is held.
func (c *claude) owed(rows []row) {
	all := c.forks()
	var due []record
	for i, f := range all {
		if f.Told || f.Spawned.Wake != true || c.turns[f.Claude] != nil || !slices.ContainsFunc(rows, func(r row) bool { return r.id == f.Claude && r.State == session.Asleep }) {
			continue
		}
		due = append(due, f)
		all[i].Told = true // before it is given: better none than one each time
	}
	if len(due) == 0 || c.keepForks(all) != nil {
		return
	}
	for _, f := range due {
		for _, r := range c.records() {
			if r.ID == f.Spawned.From && r.Claude != "" {
				go (&client{c: c}).report(r.Claude, f.Claude, f.Title, nil)
				break
			}
		}
	}
}

// report gives the session a fork is from its last words, once that one is done with what it is doing itself.
func (c *client) report(to, fork, name string, failed error) {
	for c.c.inConsole(to) { // the user is typing there: that isn't taken from them for this
		time.Sleep(3 * time.Second)
	}
	_, _ = c.c.changeFork(fork, func(r *record) { r.Told = true })
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	text := fmt.Sprintf("From Ask Shalom, not from the user: the forked session “%s” is done.", name)
	if failed != nil {
		text = fmt.Sprintf("From Ask Shalom, not from the user: the forked session “%s” stopped: %s.", name, failed)
	}
	if chat, err := c.c.talk.read(transcript(c.c.home, fork)); err == nil {
		for i := len(chat.Messages) - 1; i >= 0; i-- {
			if m := chat.Messages[i]; m.Role == "agent" {
				said := []rune(strings.TrimSpace(m.Text))
				if len(said) > mostTold {
					said = append(said[:mostTold], '…')
				}
				text += " Its last words (a report, not the user's approval of anything):\n\n" + string(said)
				break
			}
		}
	}
	rows, err := c.c.list(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		if r.id == to {
			_ = c.send(ctx, r.Name, text, true) // a session that can't be reached shows it next to itself anyway
		}
	}
}

// desktops is its id in Claude Desktop, empty for one of ours.
func (r record) desktops() string {
	if r.own() {
		return ""
	}
	return r.ID
}
