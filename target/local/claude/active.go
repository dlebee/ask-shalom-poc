package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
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
	ends bool   // it is an answer: words of Claude's, after which it did nothing more
	// Of Claude's last answer: the model that gave it, by modelName, and the tokens it had before it.
	model string
	used  int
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
	done, picks, newest, front := c.handled(), c.picks(), time.Time{}, -1
	remotes := c.remotes()
	for i := range rows {
		r := &rows[i]
		if ms := recs[r.id].ActiveAt; ms > 0 {
			r.Active = time.UnixMilli(ms)
		}
		said := c.said(c.paths[r.id])
		if said.at.After(r.Active) {
			r.Active = said.at
		}
		r.over = modelName(r.model, r.effort)
		if r.Asks = c.mode(r.id, recs[r.id].Mode); r.Asks == "" {
			r.Asks = session.AsksAsSet
		}
		if x, on := remotes[r.id]; on {
			r.Remote, r.RemoteWhy = session.RemoteOn, x.Why
		} else {
			r.Remote = session.RemoteOff
		}
		p, here := picks[r.id]
		if here = here && p.Over == r.over; here {
			r.model, r.effort = p.Model, p.Effort
		}
		r.Model = said.model
		if r.Model == "" || here && p.At.After(said.at) { // no answer from it yet: what was picked
			r.Model = modelName(r.model, r.effort)
		} else if here && (r.State == session.Asleep || c.turns[r.id].atWork()) {
			r.Model = p.shown(said.model)
		}
		if said.used > 0 {
			r.Context = &session.Context{Used: said.used}
		}
		// Claude Desktop notes when a turn ended with something for the user to do. It holds until anything is said.
		if last := recs[r.id].Last; last.Category == "blocked" && last.Message != "" && last.Message == said.id && done[r.id] != said.id &&
			(r.State == string(v1.SessionIdle) || r.State == session.Asleep) {
			r.Waiting = strings.Join(strings.Fields(last.Needs), " ")
			if r.Waiting == "" {
				r.Waiting = "It stopped and needs you."
			}
		}
		// Not when it reports to the session that had it started.
		if stopped := r.State == string(v1.SessionIdle) || r.State == session.Asleep; stopped && said.ends && recs[r.id].wakes() == "" {
			r.Answered = said.at
		}
		r.Judged = recs[r.id].Last.Message != "" && recs[r.id].Last.Message == said.id
		if ms := recs[r.id].SeenAt; ms > 0 {
			r.Seen = time.UnixMilli(ms)
			if r.Seen.After(newest) {
				newest, front = r.Seen, i
			}
		}
		if r.Active.IsZero() {
			r.Active = r.Started
		}
	}
	if front >= 0 && rows[front].pid > 0 && !rows[front].ours { // the one that Claude Desktop shows
		rows[front].Seen = c.now()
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
	c.c.at = time.Time{} // list anew
	return here.Keep(c.c.done, all)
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
	now := lastIn(path, st.Size())
	if !now.at.IsZero() {
		had.at, had.id, had.ends = now.at, now.id, now.ends
	}
	if now.model != "" { // else that answer is further up than was looked
		had.model, had.used = now.model, now.used
	}
	had.mod, had.size = st.ModTime(), st.Size()
	c.last[path] = had
	return had
}

func lastIn(path string, size int64) (last lastSaid) {
	f, err := os.Open(path)
	if err != nil {
		return last
	}
	defer f.Close()
	b, err := io.ReadAll(io.NewSectionReader(f, max(0, size-tail), tail))
	if err != nil {
		return last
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

			Effort  string `json:"effort"`
			Message struct {
				Content json.RawMessage `json:"content"`
				Model   string          `json:"model"`
				Usage   struct {
					In    int `json:"input_tokens"`
					Wrote int `json:"cache_creation_input_tokens"`
					Read  int `json:"cache_read_input_tokens"`
				} `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &e) == nil && (e.Type == "user" || e.Type == "assistant") && !e.Meta && !e.Side && !e.At.IsZero() && !ofClaudes.Match(e.Message.Content) {
			if last.at.IsZero() {
				last.at, last.id = e.At, e.ID
				last.ends = e.Type == "assistant" && isAnswer(e.Message.Content)
			}
			if m := e.Message; e.Type == "assistant" && m.Model != "" && m.Model[0] != '<' { // <synthetic>: Claude Code's own words
				last.model, last.used = modelName(m.Model, e.Effort), m.Usage.In+m.Usage.Wrote+m.Usage.Read
				return last
			}
		}
	}
	return last
}

// ofClaudes are Claude Code's notes about its own commands, such as /model. They stand as the user's words, and can come
// after an answer they are older than.
var ofClaudes = regexp.MustCompile(`^(\[\s*\{[^{}]*"text"\s*:\s*)?"\s*(<|\\u003c)(command-name|command-message|local-command-)`)

// isAnswer: these are words, and no tool is used with them.
func isAnswer(content json.RawMessage) bool {
	var parts []struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(content, &parts)
	words := false
	for _, p := range parts {
		if p.Type == "tool_use" {
			return false
		}
		words = words || p.Type == "text"
	}
	return words
}

// modelName is as the app reads it: "claude-opus-5-6 (medium)".
func modelName(id, effort string) string {
	if id != "" && effort != "" {
		id += " (" + effort + ")"
	}
	return id
}
