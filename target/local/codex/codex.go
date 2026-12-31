// Package codex is ChatGPT's coding agent on this computer: the owner's Codex sessions, those of the ChatGPT app too. It
// goes on with them through a server of its own (package appserver).
//
// A session has one writer at a time. While it is open in the ChatGPT app or a terminal it can be read here, not written to.
// What it is allowed to do is up to the owner's own Codex settings; whatever Codex asks, the owner answers.
package codex

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/appserver"
	"github.com/dlebee/ask-shalom-poc/pictures"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom/cli"
	"github.com/dlebee/ask-shalom-poc/target"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
	"github.com/dlebee/ask-shalom-poc/target/local/tally"
)

const (
	Kind = "codex"

	most      = 30               // sessions shown, the last used
	fresh     = time.Second      // a list this young is used again
	slow      = 4 * time.Second  // it has this long to give the list
	again     = 10 * time.Second // after it couldn't be started
	elsewhere = 10 * time.Minute // for how long it counts as open elsewhere, once Codex said so

	// OpenThere is the note on one of those.
	OpenThere = "Open in ChatGPT: write to it there"
)

// Program is it as one of the programs of this computer (package local).
type Program struct{ c *codex }

// Missing says why there can't be any sessions on this computer, if so.
func Missing() error {
	if _, err := cli.Find("codex"); err != nil {
		return errors.New("Codex isn't on this Mac: install its codex command first")
	}
	return nil
}

func New() *Program { return &Program{newCodex()} }

func (p *Program) Kind() string { return Kind }

func (p *Program) Role() string {
	return "ChatGPT's coding agent, Codex, on this computer. Its sessions are the user's own; each works in one folder (workspace)."
}

func (p *Program) Sessions() target.SessionClient { return &client{p.c} }

// WritePicture saves one for the owner's messages.
func (p *Program) WritePicture(name string, data []byte) (string, error) {
	return pictures.Save(p.c.pics, name, data, time.Now())
}

// server is an app-server, or in tests something like it.
type server interface {
	Ask(ctx context.Context, method string, params, out any) error
	Reply(id json.RawMessage, result any) error
	Refuse(id json.RawMessage, why string) error
}

type codex struct {
	start func(ctx context.Context, said func(appserver.Event)) (server, error)
	home  string
	pics  string
	temp  []string // sessions in these folders aren't the owner's work

	starting sync.Mutex // held while the server starts

	mu      sync.Mutex
	srv     server
	failed  error // why it couldn't be started, at failedAt
	at      time.Time
	rows    []row
	rowsAt  time.Time
	ids     map[string]string // every name seen -> its session, to know one again after a rename
	live    map[string]*live
	windows map[string]*session.Context
	asksOf  map[string]howAsked // as in asksFile, once read

	counts tally.Book
}

func newCodex() *codex {
	home, _ := os.UserHomeDir()
	return &codex{counts: tally.Book{Path: filepath.Join(home, ".shalom", "statistics", "codex.json")}, home: here.Real(home), pics: filepath.Join(home, ".shalom", "codex", "pictures"), ids: map[string]string{}, live: map[string]*live{}, windows: map[string]*session.Context{},
		temp: []string{"/tmp", "/private/tmp", "/var/folders", "/private/var/folders", filepath.Clean(os.TempDir())},
		start: func(ctx context.Context, said func(appserver.Event)) (server, error) {
			return appserver.Start(ctx, home, said)
		}}
}

// thread is a session as Codex tells it.
type thread struct {
	ID         string
	Name       string
	Preview    string // the first words
	CWD        string
	Model      string
	Effort     string `json:"reasoningEffort"`
	CreatedAt  int64  // s
	UpdatedAt  int64
	RecencyAt  int64
	ForkedFrom string `json:"forkedFromId"`
	Status     struct{ Type string }
}

type row struct {
	session.Session
	id, cwd, dir  string
	model, effort string
}

// ask is something Codex waits for the owner to say.
type ask struct {
	id      json.RawMessage
	text    string
	yes, no any // what to reply
}

// live is what is known of a session that goes on here.
type live struct {
	op sync.Mutex // held while it is taken up, given a text or let go

	// The rest is under codex.mu.
	thread    *thread // of one started here, until Codex lists it
	sending   bool    // a text is on its way; its turn hasn't begun
	turn      string  // at work
	items     []item  // of the last turn, as they come
	plan      *session.Plan
	asks      []ask
	why       string    // the last turn failed
	answered  time.Time // when it was done
	elsewhere time.Time // Codex said that another program has it
	pick      *session.ModelPick
	later     []string        // for when it is done
	box       json.RawMessage // its sandbox, once Codex told it
}

func (l *live) atWork() bool { return l != nil && (l.sending || l.turn != "") }

// of is a session's, made if there is none. c.mu is held.
func (c *codex) of(id string) *live {
	if c.live[id] == nil {
		c.live[id] = &live{}
	}
	return c.live[id]
}

// server starts it when it isn't there.
func (c *codex) server(ctx context.Context) (server, error) {
	c.starting.Lock()
	defer c.starting.Unlock()
	c.mu.Lock()
	srv, failed := c.srv, c.failed
	if failed != nil && time.Since(c.at) > again {
		failed = nil
	}
	c.mu.Unlock()
	if srv != nil || failed != nil {
		return srv, failed
	}
	gone := false
	srv, err := c.start(ctx, func(e appserver.Event) {
		if e.Method == appserver.Gone {
			c.mu.Lock()
			gone = true
			c.mu.Unlock()
		}
		c.said(e)
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil && gone {
		err = appserver.ErrStopped
	}
	if c.failed, c.at = err, time.Now(); err != nil {
		return nil, err
	}
	c.srv = srv
	return srv, nil
}

func (c *codex) ask(ctx context.Context, method string, params, out any) error {
	srv, err := c.server(ctx)
	if err != nil {
		return err
	}
	return srv.Ask(ctx, method, params, out)
}

// list are the sessions used last, the oldest first.
func (c *codex) list(ctx context.Context) ([]row, error) {
	c.mu.Lock()
	rows, young := c.rows, time.Since(c.rowsAt) < fresh
	c.mu.Unlock()
	if young {
		return rows, nil
	}
	ctx, cancel := context.WithTimeout(ctx, slow)
	defer cancel()
	var got struct{ Data []thread }
	// Without kinds it gives the ones people open, not sub-agents or scripts.
	if err := c.ask(ctx, "thread/list", map[string]any{"limit": most, "sortKey": "recency_at", "archived": false}, &got); err != nil {
		if ctx.Err() != nil {
			err = errors.New("Codex didn't list its sessions in time")
		}
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rows, c.rowsAt = c.shown(got.Data), time.Now()
	return c.rows, nil
}

// shown makes them ours. c.mu is held.
func (c *codex) shown(list []thread) []row {
	for id, l := range c.live {
		if l.thread == nil {
			continue
		}
		if slices.ContainsFunc(list, func(t thread) bool { return t.ID == id }) {
			l.thread = nil
		} else {
			list = append(list, *l.thread)
		}
	}
	rows, named, dirs, forks := []row{}, map[string]int{}, map[string]string{}, map[string]string{}
	for _, t := range list {
		cwd := here.Real(t.CWD)
		if t.CWD == "" || slices.ContainsFunc(c.temp, func(d string) bool { return here.Within(cwd, d) }) {
			continue
		}
		name := t.Name
		if name == "" {
			name = firstWords(t.Preview)
		}
		// Names are part of addresses that "/" separates.
		if name = strings.Join(strings.Fields(strings.ReplaceAll(name, "/", "-")), " "); name == "" {
			name = "session " + short(t.ID)
		}
		named[name]++
		dir := here.Project(cwd, c.home)
		dirs[dir], forks[t.ID] = "", t.ForkedFrom
		r := row{id: t.ID, cwd: cwd, dir: dir, model: t.Model, effort: t.Effort, Session: session.Session{Name: name, State: session.Asleep, Worktree: here.IsWorktree(cwd, c.home),
			Started: time.Unix(t.CreatedAt, 0), Active: time.Unix(max(t.UpdatedAt, t.RecencyAt), 0), Context: c.windows[t.ID]}}
		c.state(&r, t.Status.Type)
		r.Model = modelName(r.model, r.effort)
		r.Asks, r.CanAsk = cmp.Or(c.modes()[t.ID].Mode, session.AsksAsSet), canAsk
		rows = append(rows, r)
	}
	here.NameDirs(dirs, c.home)
	names := map[string]string{}
	for i := range rows {
		r := &rows[i]
		r.Workspace = dirs[r.dir]
		if named[r.Name] > 1 { // all of them, not a number: that would come to mean another one
			r.Name += " " + short(r.id)
		}
		c.ids[r.Name], names[r.id] = r.id, r.Name
	}
	for i := range rows {
		r := &rows[i]
		r.From = names[forks[r.id]]
		for up, n := forks[r.id], 0; names[up] != "" && n < 20; up, n = forks[up], n+1 {
			r.Parent = names[up]
		}
	}
	slices.SortStableFunc(rows, func(a, b row) int { return a.Started.Compare(b.Started) })
	return rows
}

// state sets what it is doing. The status is that of our server: one at work elsewhere can't be told from one that nobody
// has open. c.mu is held.
func (c *codex) state(r *row, status string) {
	l := c.live[r.id]
	if status != "" && status != "notLoaded" {
		r.Owner = session.InShalom
	}
	switch status {
	case "idle":
		r.State = string(v1.SessionIdle)
	case "active":
		r.State = string(v1.SessionRunning)
	case "systemError":
		r.State, r.Note = string(v1.SessionFailed), "Codex has a problem with this session"
	}
	if l == nil {
		return
	}
	if l.pick != nil {
		r.model, r.effort = l.pick.Model, l.pick.Effort
	}
	switch {
	case len(l.asks) > 0:
		r.State, r.Ask = string(v1.SessionNeedsYou), l.asks[0].text
	case l.atWork():
		r.State = string(v1.SessionRunning)
	case time.Since(l.elsewhere) < elsewhere:
		r.State, r.Owner, r.Note = session.Asleep, session.InCodex, OpenThere
		return
	case l.why != "":
		r.State, r.Note = string(v1.SessionFailed), l.why
	case !l.answered.IsZero() && r.Active.Before(l.answered.Add(2*time.Second)): // nothing was said since
		r.Answered = l.answered
	}
	if l.atWork() {
		r.Owner = session.InShalom
	}
}

// find is the session called name now, or the one that was until it got another name.
func (c *codex) find(ctx context.Context, name string) (row, error) {
	rows, err := c.list(ctx)
	if err != nil {
		return row{}, err
	}
	c.mu.Lock()
	id := c.ids[name]
	c.mu.Unlock()
	i := slices.IndexFunc(rows, func(r row) bool { return r.Name == name })
	if i < 0 {
		i = slices.IndexFunc(rows, func(r row) bool { return id != "" && r.id == id })
	}
	if i < 0 {
		return row{}, fmt.Errorf("ChatGPT has no session %q on this computer", name)
	}
	return rows[i], nil
}

// stale has the sessions listed anew. c.mu is held.
func (c *codex) stale() { c.rowsAt = time.Time{} }

// short is from the end: the ids begin with the time.
func short(id string) string { return id[max(0, len(id)-4):] }

func firstWords(s string) string {
	s = strings.Join(strings.Fields(pictures.Mark.ReplaceAllString(s, "")), " ")
	r := []rune(s)
	if len(r) <= 60 {
		return s
	}
	s = string(r[:60])
	if i := strings.LastIndexByte(s, ' '); i > 30 {
		s = s[:i]
	}
	return s + "…"
}

// modelName is as the app reads it: "gpt-5 (medium)".
func modelName(id, effort string) string {
	if id != "" && effort != "" {
		id += " (" + effort + ")"
	}
	return id
}
