package local

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

// Claude Code keeps a note about each sub-agent beside the conversation of its session, and writes in it when that
// one is done. The format isn't documented: what can't be read is left out.

// quiet: one that wrote nothing for this long was stopped without a note of it. One command may take 10 minutes.
const quiet = 11 * time.Minute

// helpers are the sub-agents at work for a session whose conversation is at path, since its program started.
func (c *claude) helpers(path string, started time.Time) (out []session.Helper) {
	if path == "" {
		return nil
	}
	notes, _ := filepath.Glob(filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents", "agent-*.meta.json"))
	for _, f := range notes { // by name: the order stays
		base := strings.TrimSuffix(f, ".meta.json")
		st, err := os.Stat(base + ".jsonl")
		if err != nil || c.now().Sub(st.ModTime()) > quiet || st.ModTime().Before(started) {
			continue
		}
		var n struct {
			Kind     string `json:"agentType"`
			Task     string `json:"description"`
			Finished bool   `json:"finished"`
		}
		b, err := os.ReadFile(f)
		if err != nil || json.Unmarshal(b, &n) != nil || n.Finished {
			continue
		}
		task := strings.Join(strings.Fields(n.Task), " ")
		if task == "" {
			task = n.Kind
		}
		out = append(out, session.Helper{ID: strings.TrimPrefix(filepath.Base(base), "agent-"), Task: task})
	}
	return out
}
