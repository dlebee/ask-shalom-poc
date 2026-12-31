package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
	"github.com/dlebee/ask-shalom-poc/target/local/tally"
)

// This file counts what was used, from the files Codex keeps of its sessions, one for each and for each sub-agent (its
// check of a session's steps is one too). A line token_usage_record is one answer of a model, with what it took.
//
// A sub-agent's or fork's file begins with a copy of the conversation so far. Its lines have the time of the copy, so they
// take no time, and the ones counted here name their session, which is the other one.

type line struct {
	Timestamp time.Time
	Type      string
	Payload   struct {
		Type   string
		ID     string
		Parent string `json:"parent_thread_id"`
		CWD    string
		Thread string `json:"thread_id"`
		Model  string
		Usage  struct {
			Input  int64 `json:"input_tokens"` // with the next two in it
			Cached int64 `json:"cached_input_tokens"`
			Kept   int64 `json:"cache_write_input_tokens"`
			Output int64 `json:"output_tokens"` // thinking included
		}
		Item struct{ Type, Server, Tool string }
	}
}

// notTools are the items that aren't a tool it used.
var notTools = []string{"", "Reasoning", "AgentMessage", "UserMessage", "ContextCompaction", "SubAgentActivity", "Plan", "HookPrompt"}

// toolNames are ours for some, as items are named after what they are.
var toolNames = map[string]string{"CommandExecution": "Commands", "FileChange": "Edits", "WebSearch": "Web search", "ImageView": "Look at a picture", "ImageGeneration": "Make a picture", "Extension": "Extensions"}

func readCounts(path string, f *tally.File) error {
	return f.Lines(path, func(b []byte) {
		// Most of a file is words and what tools gave: only the time matters of those.
		var l line
		if json.Unmarshal(b, &l) != nil || l.Timestamp.IsZero() {
			return
		}
		p := l.Payload
		if l.Type == "session_meta" && f.ID == "" { // the first is its own
			f.ID, f.Parent, f.Dir = p.ID, p.Parent, p.CWD
		}
		now := l.Timestamp.UnixMilli()
		if f.Turn > 0 && now > f.Turn && p.Type != "task_started" { // the turn before one that starts was cut off
			f.At(l.Timestamp).Work += min(now-f.Turn, tally.LongestStep.Milliseconds())
			f.Turn = now
		}
		switch {
		case p.Type == "task_started":
			f.Turn = now
		case p.Type == "task_complete" || p.Type == "turn_aborted":
			f.Turn = 0
		case p.Thread != f.ID:
		case l.Type == "token_usage_record":
			u := f.At(l.Timestamp)
			u.Answers++
			u.Spend(p.Model, session.Tokens{Input: max(0, p.Usage.Input-p.Usage.Cached-p.Usage.Kept), Read: p.Usage.Cached, Written: p.Usage.Kept, Output: p.Usage.Output})
		case p.Type != "item_completed":
		case p.Item.Type == "UserMessage":
			f.At(l.Timestamp).Messages++
		case p.Item.Type == "McpToolCall" && p.Item.Tool != "":
			f.At(l.Timestamp).Use("mcp__"+p.Item.Server+"__"+p.Item.Tool, 1)
		case !slices.Contains(notTools, p.Item.Type):
			name := toolNames[p.Item.Type]
			if name == "" {
				name = p.Item.Type
			}
			f.At(l.Timestamp).Use(name, 1)
		}
	})
}

func (c *client) Counts() bool { return true }

// Stats implements target.Counter.
func (c *client) Stats(ctx context.Context, progress func(done, total int)) ([]session.Stats, error) {
	dir := filepath.Join(c.c.home, ".codex")
	files := map[string]string{}
	for _, d := range []string{"archived_sessions", "sessions"} {
		_ = filepath.WalkDir(filepath.Join(dir, d), func(p string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() && strings.HasSuffix(p, ".jsonl") {
				files[filepath.Base(p)] = p // archiving moves it
			}
			return nil
		})
	}
	var listed []tally.Listed
	if rows, err := c.c.list(ctx); err == nil { // without it they go by what they were last called
		for _, r := range rows {
			listed = append(listed, tally.Listed{ID: r.id, Name: r.Name, Workspace: r.Workspace, Dir: r.dir})
		}
	}
	all, err := c.c.counts.Stats(ctx, files, readCounts, listed, c.c.home, func(d string) bool {
		return slices.ContainsFunc(c.c.temp, func(t string) bool { return here.Within(d, t) })
	}, progress)
	names := indexNames(filepath.Join(dir, "session_index.jsonl"))
	for i, s := range all {
		if !s.Listed && names[s.ID] != "" {
			all[i].Name = names[s.ID]
		}
	}
	return all, err
}

// indexNames are the names Codex gave sessions, archived ones too. The last line of one is the one to go by.
func indexNames(path string) map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for s := bufio.NewScanner(bytes.NewReader(b)); s.Scan(); {
		var l struct {
			ID   string
			Name string `json:"thread_name"`
		}
		if json.Unmarshal(s.Bytes(), &l) == nil && l.Name != "" {
			out[l.ID] = l.Name
		}
	}
	return out
}
