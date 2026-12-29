package local

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
)

// When something was last said in a session. The time of its file doesn't tell: Claude also writes to it when it
// puts a session to sleep.

const tail = 128 << 10 // bytes at the end of a conversation that are looked through

// lastSaid is what was found in a file, for as long as it stays the same.
type lastSaid struct {
	mod  time.Time
	size int64
	at   time.Time
	id   string // of that message
}

// active sets when each session was last used and whether it waits for the user. Last used is by Claude Desktop's records, or by the conversation, which also
// has what Ask Shalom went on with. Without either it is when the session started.
func (c *claude) active(rows []row, recs map[string]record) {
	if now := c.now(); now.Sub(c.pathsAt) > time.Minute {
		dir := os.Getenv("CLAUDE_CONFIG_DIR")
		if dir == "" {
			dir = filepath.Join(c.home, ".claude")
		}
		all, _ := filepath.Glob(filepath.Join(dir, "projects", "*", "*.jsonl"))
		c.paths, c.pathsAt = map[string]string{}, now
		for _, p := range all {
			c.paths[strings.TrimSuffix(filepath.Base(p), ".jsonl")] = p
		}
	}
	done := c.handled()
	for i := range rows {
		r := &rows[i]
		if ms := recs[r.id].ActiveAt; ms > 0 {
			r.Active = time.UnixMilli(ms)
		}
		said := c.said(c.paths[r.id])
		if said.at.After(r.Active) {
			r.Active = said.at
		}
		// Claude Desktop notes when a turn ended with something for the user to do. It holds until anything is said.
		if last := recs[r.id].Last; last.Category == "blocked" && last.Message != "" && last.Message == said.id && done[r.id] != said.id &&
			(r.State == string(v1.SessionIdle) || r.State == session.Asleep) {
			r.Waiting = strings.Join(strings.Fields(last.Needs), " ")
			if r.Waiting == "" {
				r.Waiting = "It stopped and needs you."
			}
		}
		if r.Active.IsZero() {
			r.Active = r.Started
		}
	}
}

// handled are the messages, by session, after which the owner said that what they ask for is done.
func (c *claude) handled() map[string]string {
	out := map[string]string{}
	if b, err := os.ReadFile(c.done); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// Handled notes that what a session waits for is done. The session itself isn't told.
func (c *client) Handled(ctx context.Context, name string) error {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	id := c.c.said(c.c.paths[r.id]).id
	if r.Waiting == "" || id == "" {
		return nil
	}
	all := c.c.handled()
	for s := range all {
		if c.c.paths[s] == "" { // its conversation is gone
			delete(all, s)
		}
	}
	all[r.id] = id
	b, err := json.Marshal(all)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(c.c.done), 0o700)
	}
	if err == nil {
		err = os.WriteFile(c.c.done+".part", b, 0o600)
	}
	if err == nil {
		err = os.Rename(c.c.done+".part", c.c.done)
	}
	c.c.at = time.Time{} // list anew
	return err
}

func (c *claude) said(path string) lastSaid {
	st, err := os.Stat(path)
	if path == "" || err != nil {
		return lastSaid{}
	}
	had, ok := c.last[path]
	if ok && had.mod.Equal(st.ModTime()) && had.size == st.Size() {
		return had
	}
	if at, id := lastIn(path, st.Size()); !at.IsZero() {
		had.at, had.id = at, id
	}
	had.mod, had.size = st.ModTime(), st.Size()
	c.last[path] = had
	return had
}

func lastIn(path string, size int64) (time.Time, string) {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, ""
	}
	defer f.Close()
	b, err := io.ReadAll(io.NewSectionReader(f, max(0, size-tail), tail))
	if err != nil {
		return time.Time{}, ""
	}
	for len(b) > 0 {
		i := bytes.LastIndexByte(b, '\n')
		line := b[i+1:]
		b = b[:max(i, 0)]
		var e struct {
			Type string    `json:"type"`
			ID   string    `json:"uuid"`
			At   time.Time `json:"timestamp"`
			Meta bool      `json:"isMeta"`
			Side bool      `json:"isSidechain"`
		}
		if json.Unmarshal(line, &e) == nil && (e.Type == "user" || e.Type == "assistant") && !e.Meta && !e.Side && !e.At.IsZero() {
			return e.At, e.ID
		}
	}
	return time.Time{}, ""
}
