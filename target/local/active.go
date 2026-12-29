package local

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// When something was last said in a session. The time of its file doesn't tell: Claude also writes to it when it
// puts a session to sleep.

const tail = 128 << 10 // bytes at the end of a conversation that are looked through

// lastSaid is what was found in a file, for as long as it stays the same.
type lastSaid struct {
	mod  time.Time
	size int64
	at   time.Time
}

// active sets when each session was last used: by Claude Desktop's records, or by the conversation, which also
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
	for i := range rows {
		r := &rows[i]
		if ms := recs[r.id].ActiveAt; ms > 0 {
			r.Active = time.UnixMilli(ms)
		}
		if at := c.said(c.paths[r.id]); at.After(r.Active) {
			r.Active = at
		}
		if r.Active.IsZero() {
			r.Active = r.Started
		}
	}
}

func (c *claude) said(path string) time.Time {
	st, err := os.Stat(path)
	if path == "" || err != nil {
		return time.Time{}
	}
	had, ok := c.last[path]
	if ok && had.mod.Equal(st.ModTime()) && had.size == st.Size() {
		return had.at
	}
	if at := lastIn(path, st.Size()); !at.IsZero() {
		had.at = at
	}
	had.mod, had.size = st.ModTime(), st.Size()
	c.last[path] = had
	return had.at
}

func lastIn(path string, size int64) time.Time {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}
	}
	defer f.Close()
	b, err := io.ReadAll(io.NewSectionReader(f, max(0, size-tail), tail))
	if err != nil {
		return time.Time{}
	}
	for len(b) > 0 {
		i := bytes.LastIndexByte(b, '\n')
		line := b[i+1:]
		b = b[:max(i, 0)]
		var e struct {
			Type string    `json:"type"`
			At   time.Time `json:"timestamp"`
			Meta bool      `json:"isMeta"`
			Side bool      `json:"isSidechain"`
		}
		if json.Unmarshal(line, &e) == nil && (e.Type == "user" || e.Type == "assistant") && !e.Meta && !e.Side && !e.At.IsZero() {
			return e.At
		}
	}
	return time.Time{}
}
