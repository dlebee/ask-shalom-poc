package local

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
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom/cli"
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

	start func(job) (run, error) // wake.go
	turns map[string]*turn       // by session

	desktop string          // where Claude Desktop keeps its records (family.go)
	read    map[string]kept // by file

	mods string // where sessions with the mod keep their files (send.go)
	talk talk

	paths   map[string]string // conversations, by session (active.go)
	pathsAt time.Time
	last    map[string]lastSaid    // by path
	wrote   map[string]askedOthers // the same
	done    string                 // the file of handled
}

func newClaude() *claude {
	home, _ := os.UserHomeDir()
	return &claude{run: runClaude, home: real(home), now: time.Now, ids: map[string]string{}, sent: map[string]sent{}, given: map[string][]given{}, mods: modDir(home), alive: alive, above: above, show: show, start: startClaude, turns: map[string]*turn{}, last: map[string]lastSaid{}, done: filepath.Join(filepath.Dir(modDir(home)), "handled.json"),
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
	list = c.once(list)
	asleep, parents, from, recs := c.family(list)
	for i, s := range list {
		if t := c.turns[s.ID]; t.atWork() && !t.left && recs[s.ID].Title != "" { // Claude names it otherwise while it runs for us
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
		dir := project(real(s.CWD), c.home)
		dirs[dir] = ""
		named[name]++
		rows = append(rows, row{id: s.ID, host: recs[s.ID].ID, pid: s.PID, dir: dir, cwd: real(s.CWD), model: recs[s.ID].Model, effort: recs[s.ID].Effort, Session: session.Session{Name: name, Worktree: recs[s.ID].ID != "" && isWorktree(real(s.CWD), c.home), State: state(s.Status), Started: time.UnixMilli(s.StartedAt)}})
	}
	c.nameDirs(dirs)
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
		mine := t.atWork() && s.PID == t.run.pid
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
			if mine {
				out[i] = s
			}
		} else if !mine && (t.atWork() && first.PID == t.run.pid || s.StartedAt > first.StartedAt) {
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
		if within(dir, t) {
			return true
		}
	}
	return false
}

func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/")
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

// nameDirs names each folder after its last part; where two share that, their parents tell them apart.
func (c *claude) nameDirs(dirs map[string]string) {
	count := map[string]int{}
	for d := range dirs {
		count[filepath.Base(d)]++
	}
	for d := range dirs {
		n := filepath.Base(d)
		switch {
		case d == c.home:
			n = session.DefaultWorkspace
		case count[n] > 1 || n == session.DefaultWorkspace:
			n += " (" + strings.TrimPrefix(strings.TrimPrefix(filepath.Dir(d), c.home), "/") + ")"
		}
		dirs[d] = n
	}
}

// real is the one path of a folder that links lead to by several.
func real(dir string) string {
	if p, err := filepath.EvalSymlinks(dir); err == nil {
		return p
	}
	return filepath.Clean(dir)
}

// project is the folder a session's work belongs to: the git project dir is in, the main one for a
// worktree, else dir itself. A home folder kept in git is no project.
func project(dir, home string) string {
	for d := dir; d != home && d != filepath.Dir(d); d = filepath.Dir(d) {
		st, err := os.Lstat(filepath.Join(d, ".git"))
		if err != nil {
			continue
		}
		if st.IsDir() {
			return d
		}
		// A worktree's .git is a file: "gitdir: /main/.git/worktrees/name".
		b, _ := os.ReadFile(filepath.Join(d, ".git"))
		g := strings.TrimSpace(strings.TrimPrefix(string(b), "gitdir:"))
		if !filepath.IsAbs(g) {
			g = filepath.Join(d, g)
		}
		if main, _, ok := strings.Cut(filepath.ToSlash(filepath.Clean(g)), "/.git/worktrees/"); ok {
			return real(main)
		}
		return d
	}
	return dir
}

// isWorktree: dir is in a git worktree, not in the main folder of its project.
func isWorktree(dir, home string) bool {
	for d := dir; d != home && d != filepath.Dir(d); d = filepath.Dir(d) {
		if st, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return !st.IsDir()
		}
	}
	return false
}

// origin is the remote a project was cloned from, without credentials, "" when there is none.
func origin(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil {
		return ""
	}
	in := false
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[") {
			in = l == `[remote "origin"]`
			continue
		}
		if k, u, ok := strings.Cut(l, "="); in && ok && strings.TrimSpace(k) == "url" {
			u = strings.TrimSpace(u)
			if scheme, rest, ok := strings.Cut(u, "://"); ok {
				host, path, _ := strings.Cut(rest, "/")
				u = scheme + "://" + host[strings.LastIndex(host, "@")+1:] + "/" + path
			}
			return u
		}
	}
	return ""
}
