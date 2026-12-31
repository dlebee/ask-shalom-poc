package acpagent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/tally"
)

// Grok Build keeps a usage.json for each session, with what each turn took. It doesn't say when a turn began, nor which tools
// it used: the first is taken from the time of the message before its end, the second is not told.

type grokTokens struct {
	Input  int64 `json:"inputTokens"` // with the next two in it
	Cached int64 `json:"cachedReadTokens"`
	Kept   int64 `json:"cacheCreationTokens"`
	Output int64 `json:"outputTokens"` // thinking included
}

type grokTurn struct {
	ID     string                `json:"turnId"`
	Ended  time.Time             `json:"endedAt"`
	Calls  int                   `json:"modelCalls"`
	Models map[string]grokTokens `json:"modelUsage"`
}

// Counts: Cursor and OpenCode don't, as no numbers of tokens were found in Cursor's files, and OpenCode's weren't looked at.
func (c *client) Counts() bool { return c.p.kind == KindGrok }

// Stats implements target.Counter.
func (c *client) Stats(ctx context.Context, progress func(done, total int)) ([]session.Stats, error) {
	if !c.Counts() {
		return nil, nil
	}
	grok := filepath.Join(c.p.home, ".grok")
	paths, _ := filepath.Glob(filepath.Join(grok, "agent-host", "sessions", "*", "usage.json"))
	files := map[string]string{}
	for _, p := range paths {
		files[filepath.Base(filepath.Dir(p))] = p
	}
	var listed []tally.Listed
	if rows, err := c.p.list(ctx); err == nil {
		for _, r := range rows {
			listed = append(listed, tally.Listed{ID: r.id, Name: r.Name, Workspace: r.Workspace, Dir: r.dir})
		}
	}
	var sent map[string][]time.Time
	return c.p.counts.Stats(ctx, files, func(path string, f *tally.File) error {
		if sent == nil {
			sent = grokSent(filepath.Join(grok, "sessions"))
		}
		return readGrok(path, f, sent)
	}, listed, c.p.home, c.p.leftOut, progress)
}

func readGrok(path string, f *tally.File, sent map[string][]time.Time) error {
	var meta struct {
		ID    string   `json:"sessionId"`
		Title string   `json:"title"`
		Dirs  []string `json:"workspacePaths"`
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(path), "meta.json"))
	if err == nil {
		err = json.Unmarshal(b, &meta)
	}
	if err != nil {
		return err
	}
	var all struct{ Turns []grokTurn }
	if b, err = os.ReadFile(path); err == nil {
		err = json.Unmarshal(b, &all)
	}
	if err != nil {
		return err
	}
	if f.ID = meta.ID; f.Name == "" {
		f.Name = clean(meta.Title)
	}
	if len(meta.Dirs) > 0 {
		f.Dir = meta.Dirs[0]
	}
	var before time.Time // the end of the last turn
	for _, t := range all.Turns {
		if t.Ended.IsZero() {
			continue
		}
		u := f.At(t.Ended)
		u.Answers += t.Calls
		for m, n := range t.Models {
			u.Spend(m, session.Tokens{Input: max(0, n.Input-n.Cached-n.Kept), Read: n.Cached, Written: n.Kept, Output: n.Output})
		}
		if !strings.HasPrefix(t.ID, "usage:") { // that is more of what a turn took, not another one
			u.Messages++
		}
		if t.Ended.After(before) {
			for _, s := range sent[meta.ID] {
				// One sent while it still worked waited for that end, and is written down a moment before or after it.
				if s.After(before.Add(-time.Second)) && s.Before(t.Ended) {
					if s.Before(before) {
						s = before
					}
					u.Work += min(t.Ended.Sub(s), tally.LongestStep+time.Duration(t.Calls)*time.Minute).Milliseconds() // one long step, and its others
					break
				}
			}
			before = t.Ended
		}
	}
	return nil
}

// grokSent are the times of the user's messages by session, in order. Grok keeps them by folder.
func grokSent(dir string) map[string][]time.Time {
	out := map[string][]time.Time{}
	paths, _ := filepath.Glob(filepath.Join(dir, "*", "prompt_history.jsonl"))
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		s := bufio.NewScanner(bytes.NewReader(b))
		s.Buffer(nil, 64<<20)
		for s.Scan() {
			var l struct {
				Timestamp time.Time
				Session   string `json:"session_id"`
			}
			if json.Unmarshal(s.Bytes(), &l) == nil && l.Session != "" {
				out[l.Session] = append(out[l.Session], l.Timestamp)
			}
		}
	}
	return out
}
