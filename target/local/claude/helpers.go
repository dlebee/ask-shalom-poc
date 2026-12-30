package claude

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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

// runs takes out what a session has started by a command, such as claude -p in a script: Claude lists it like a session.
// It is a helper of that session. by is their sessions' ids.
func (c *claude) runs(list []listing, recs map[string]record) (rest []listing, by map[string][]session.Helper) {
	ids := map[int]string{}
	for _, l := range list {
		if l.PID > 0 {
			ids[l.PID] = l.ID
		}
	}
	var up map[int]int
	by = map[string][]session.Helper{}
	for _, l := range list {
		of := ""
		if recs[l.ID].ID == "" && l.PID > 0 && c.above != nil {
			if up == nil {
				up = c.above()
			}
			for p, n := up[l.PID], 0; p > 1 && n < 20; p, n = up[p], n+1 {
				if ids[p] != "" { // the outermost: that is the one the user knows
					of = ids[p]
				}
			}
		}
		if of == "" || of == l.ID {
			rest = append(rest, l)
			continue
		}
		by[of] = append(by[of], session.Helper{ID: "run-" + short(l.ID), Task: "Claude in " + filepath.Base(l.CWD)})
	}
	return rest, by
}

func above() map[int]int {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "/bin/ps", "-axo", "pid=,ppid=").Output()
	up := map[int]int{}
	for _, l := range strings.Split(string(out), "\n") {
		if f := strings.Fields(l); len(f) == 2 {
			pid, _ := strconv.Atoi(f[0])
			up[pid], _ = strconv.Atoi(f[1])
		}
	}
	return up
}
