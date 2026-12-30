package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom/cli"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

const (
	fresh = time.Second      // a list this young is used again: the app asks from several places at once
	stale = 15 * time.Second // and up to here when claude doesn't answer just now
	slow  = 4 * time.Second  // claude has this long; it takes about 0.1 s
)

// row is one session with what only this package needs.
type row struct {
	session.Session
	id            string // Claude's own
	host          string // Claude Desktop's, when it is one of its sessions
	pid           int
	dir           string // its workspace's folder
	model, effort string // as Claude Desktop has them, or as picked here (model.go)
	over          string // what Claude Desktop has, to see it change
	own           bool   // Ask Shalom started it, or took it from a terminal
	console       bool   // it is open in its console in the app (console.go)
	ours          bool   // Ask Shalom itself goes on with it (wake.go)
	cwd           string // where it was started, in there or in a worktree of it
}

// claude is the Claude Code on this computer, asked with its own command.
type claude struct {
	run  func(ctx context.Context) ([]byte, error) // claude agents --json
	home string
	temp []string // sessions in these folders aren't the owner's work
	now  func() time.Time

	mu    sync.Mutex // held while claude runs: whoever comes meanwhile gets the same list
	rows  []row
	at    time.Time
	ids   map[string]string  // every name seen -> its session, to know one again after a rename
	sent  map[string]sent    // by session: words given to it that it hasn't answered yet
	given map[string][]given // on their way, by session

	alive func(pid int) bool
	above func() map[int]int     // each process, and the one that started it
	show  func(url string) error // open.go

	start  func(job) (run, error) // wake.go
	models func(context.Context) []session.Model
	turns  map[string]*turn // by session

	consoles map[string]int      // their processes, by session (console.go)
	end      func(pid int) error // line.go
	stop     func(pid int) error // the same, without waiting for it
	tty      func(pid int) bool  // the same
	ttys     map[int]bool

	desktop string          // where Claude Desktop keeps its records (family.go)
	read    map[string]kept // by file

	mods string // where sessions with the mod keep their files (send.go)
	talk talk

	paths   map[string]string // conversations, by session (active.go)
	pathsAt time.Time
	last    map[string]lastSaid    // by path
	wrote   map[string]askedOthers // the same
	done    string                 // the file of handled
	counts  counts
}

func newClaude() *claude {
	home, _ := os.UserHomeDir()
	if testing.Testing() && os.Getenv("ASK_SHALOM_DIR") == "" {
		// A test that lists the owner's sessions must not take up the lines to them, or give their reports: that starts a second
		// Claude in a session of theirs. It happened.
		if d, err := os.MkdirTemp("", "ask-shalom-test-"); err == nil {
			_ = os.Setenv("ASK_SHALOM_DIR", d)
		}
	}
	return &claude{run: runClaude, models: cli.ClaudeModels, home: here.Real(home), now: time.Now, ids: map[string]string{}, sent: map[string]sent{}, given: map[string][]given{}, mods: modDir(home), alive: alive, above: above, show: show, start: startClaude, turns: map[string]*turn{}, consoles: map[string]int{}, end: end, stop: func(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) }, tty: tty, ttys: map[int]bool{}, last: map[string]lastSaid{}, done: filepath.Join(filepath.Dir(modDir(home)), "handled.json"),
		counts:  counts{path: filepath.Join(filepath.Dir(modDir(home)), "statistics", "claude.json")},
		desktop: filepath.Join(home, "Library", "Application Support", "Claude", "claude-code-sessions"),
		temp:    []string{"/tmp", "/private/tmp", "/var/folders", "/private/var/folders", filepath.Clean(os.TempDir())}}
}

func runClaude(ctx context.Context) ([]byte, error) {
	bin, err := cli.Find("claude")
	if err != nil {
		return nil, errors.New("Claude Code isn't installed on this computer (no claude command found), so its sessions can't be listed")
	}
	cmd := exec.CommandContext(ctx, bin, "agents", "--json")
	cmd.WaitDelay = time.Second // a child of it that holds the pipe doesn't hold us
	var errs bytes.Buffer
	cmd.Stderr = &errs
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, errors.New("claude didn't list its sessions in time")
	}
	if err != nil {
		why, _, _ := strings.Cut(strings.TrimSpace(errs.String()), "\n")
		if strings.Contains(why, "unknown option") {
			why = "update Claude Code first"
		}
		return nil, fmt.Errorf("claude agents --json: %w. %s", err, why)
	}
	return out, nil
}

// list are the owner's sessions, the oldest first.
func (c *claude) list(ctx context.Context) ([]row, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.at.IsZero() && c.now().Sub(c.at) < fresh {
		return c.rows, nil
	}
	ctx, cancel := context.WithTimeout(ctx, slow)
	defer cancel()
	out, err := c.run(ctx)
	var rows []row
	if err == nil {
		rows, err = c.parse(out)
	}
	if err != nil {
		if !c.at.IsZero() && c.now().Sub(c.at) < stale {
			return c.rows, nil
		}
		return nil, err
	}
	c.rows, c.at = rows, c.now()
	c.owed(rows)
	for _, r := range rows {
		c.ids[r.Name] = r.id
	}
	return rows, nil
}

// find is the session called name now, or the one that was until it got another name.
func (c *claude) find(ctx context.Context, name string) (row, error) {
	rows, err := c.list(ctx)
	if err != nil {
		return row{}, err
	}
	names := make([]string, len(rows))
	for i, r := range rows {
		if r.Name == name {
			return r, nil
		}
		names[i] = r.Name
	}
	c.mu.Lock()
	id := c.ids[name]
	c.mu.Unlock()
	for _, r := range rows {
		if id != "" && r.id == id {
			return r, nil
		}
	}
	return row{}, fmt.Errorf("no session %q is open on this computer (open: %s)", name, strings.Join(names, ", "))
}

// listing is a session as claude lists it.
type listing struct {
	CWD       string `json:"cwd"`
	Name      string `json:"name"`
	ID        string `json:"sessionId"`
	PID       int    `json:"pid"`
	StartedAt int64  `json:"startedAt"` // ms
	Status    string `json:"status"`
}

func (c *claude) parse(out []byte) ([]row, error) {
	var list []listing
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, errors.New("claude agents --json gave something else than its list of sessions; is Claude Code up to date?")
	}
	c.rejoin(list)
	list = c.once(list)
	asleep, parents, from, recs := c.family(list)
	for i, s := range list {
		if t := c.turns[s.ID]; (t.atWork() && !t.left || c.console(s.ID) != 0 || recs[s.ID].own()) && recs[s.ID].Title != "" { // Claude names it otherwise while it runs for us
			list[i].Name = recs[s.ID].Title
		}
	}
	list, runs := c.runs(list, recs)
	list = append(list, asleep...)
	rows, named, dirs := []row{}, map[string]int{}, map[string]string{}
	for _, s := range list {
		if s.ID == "" || s.CWD == "" || c.leftOut(s.Name, s.CWD) {
			continue
		}
		// Names are part of addresses that "/" separates.
		name := strings.Join(strings.Fields(strings.ReplaceAll(s.Name, "/", "-")), " ")
		if name == "" {
			name = "session " + short(s.ID)
		}
		dir := here.Project(here.Real(s.CWD), c.home)
		dirs[dir] = ""
		named[name]++
		rows = append(rows, row{id: s.ID, host: recs[s.ID].desktops(), own: recs[s.ID].own(), pid: s.PID, dir: dir, cwd: here.Real(s.CWD), model: recs[s.ID].Model, effort: recs[s.ID].Effort, Session: session.Session{Name: name, Worktree: recs[s.ID].ID != "" && here.IsWorktree(here.Real(s.CWD), c.home), State: state(s.Status), Started: time.UnixMilli(s.StartedAt)}})
	}
	here.NameDirs(dirs, c.home)
	for i := range rows {
		r := &rows[i]
		r.Workspace = dirs[r.dir]
		// All of the same name get a piece of their id, not a number: when one closes, a number would
		// come to mean another session.
		if named[r.Name] > 1 {
			r.Name += " " + short(r.id)
		}
	}
	c.active(rows, recs)
	names := map[string]string{}
	for _, r := range rows {
		names[r.id] = r.Name
	}
	for i := range rows {
		rows[i].Parent, rows[i].From = names[parents[rows[i].id]], names[from[rows[i].id]]
		c.waiting(&rows[i])
		if rows[i].State != session.Asleep {
			rows[i].Helpers = append(c.helpers(c.paths[rows[i].id], rows[i].Started), runs[rows[i].id]...)
		}
	}
	c.waitsOn(rows, recs)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Started.Before(rows[j].Started) })
	return rows, nil
}

// once leaves one of each session. It is there twice when the user opens one that Ask Shalom is going on with: then
// theirs counts, and ours steps aside. Of others the one opened last counts.
func (c *claude) once(list []listing) (out []listing) {
	at := map[string]int{}
	for _, s := range list {
		t := c.turns[s.ID]
		here := s.PID != 0 && s.PID == c.console(s.ID) // in its console
		mine := here || t.atWork() && s.PID == t.run.pid
		away := c.taken(s.ID)
		if away && !mine && !c.leftRunning(s.ID, s.PID) { // Claude's own process for it only waits until it is given back
			s.Status, s.PID = session.Asleep, 0
		}
		if t.atWork() && !mine && !away {
			t.leave()
		}
		i, twice := at[s.ID]
		if !twice || s.ID == "" {
			at[s.ID] = len(out)
			out = append(out, s)
			continue
		}
		if first := out[i]; away {
			if mine || c.leftRunning(s.ID, s.PID) {
				out[i] = s
			}
		} else if here || (first.PID == 0 || first.PID != c.console(s.ID)) && !mine && (t.atWork() && first.PID == t.run.pid || s.StartedAt > first.StartedAt) {
			out[i] = s
		}
	}
	return out
}

func short(id string) string { return id[:min(4, len(id))] }

// leftOut are Ask Shalom's own helpers (shalom/cli) and whatever runs in a temporary folder.
func (c *claude) leftOut(name, dir string) bool {
	if strings.HasPrefix(name, "ask-shalom-cli-") {
		return true
	}
	for _, t := range c.temp {
		if here.Within(dir, t) {
			return true
		}
	}
	return false
}

func state(status string) string {
	switch status {
	case "idle", "":
		return string(v1.SessionIdle)
	case "waiting":
		return string(v1.SessionNeedsYou)
	case session.Asleep:
		return status
	}
	return string(v1.SessionRunning)
}
