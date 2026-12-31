package acpagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/acp"
	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/pictures"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

const (
	fresh    = 3 * time.Second  // a list this young is used again
	again    = 30 * time.Second // and when it failed, or nobody is signed in, it is asked for again after this
	slow     = 4 * time.Second
	starts   = 45 * time.Second    // for its first list: Grok Build looks for updates and more then
	keepFor  = 14 * 24 * time.Hour // older ones are left out
	most     = 60                  // there can be thousands, of scripts
	openWait = 30 * time.Second
	letGo    = 10 * time.Minute // one nobody used or looked at for so long is closed, so that a terminal can have it
)

type state struct {
	starting sync.Mutex // one process
	listing  sync.Mutex // one list at a time

	mu        sync.Mutex
	conn      *acp.Conn
	with      string // the version of its env
	signedOut bool
	convs     map[string]*conv
	settings  acp.Settings // of the last conversation opened: what can be chosen
	rows      []row
	at        time.Time
	bad       error             // of the last list
	reading   chan struct{}     // closed when the list under way is there
	ids       map[string]string // every name seen -> its conversation

	near func(context.Context) []session.Workspace
	not  func(id string) bool
}

type row struct {
	session.Session
	id, cwd, dir string
}

// conv is a conversation as far as it is known here.
type conv struct {
	opening sync.Mutex

	id, cwd  string
	on       *acp.Conn // the process that has it open; nil: none
	msgs     []session.Message
	open     bool           // the last message can still grow
	tools    map[string]int // tool -> its message
	atWork   []string       // tools under way
	plan     []acp.Step
	title    string
	model    string
	started  time.Time
	active   time.Time
	answered time.Time
	running  bool
	stop     context.CancelFunc // of the turn under way
	now      bool               // the first of later goes even if this turn is cancelled
	asks     []*ask
	later    []string

	looked time.Time // when it was last read here

	saved time.Time // when the program last wrote it, as listed; another date means another program wrote
	mine  bool      // written here since

	auto   bool // it checks its steps itself, in the process that has it open
	strict bool // it is to ask again once this turn is over
}

type ask struct {
	acp.Ask
	answer chan string
}

// connect gives the process, started if it isn't running.
func (p *Program) connect(ctx context.Context) (*acp.Conn, error) {
	p.starting.Lock()
	defer p.starting.Unlock()
	p.mu.Lock()
	c, with := p.conn, p.with
	p.mu.Unlock()
	now := ""
	if p.version != nil {
		now = p.version()
	}
	if c != nil {
		select {
		case <-c.Gone():
		default:
			if with == now || p.busy() {
				return c, nil
			}
			c.Stop() // it only reads that when it starts; what is said is kept
		}
	}
	command, err := p.command()
	if err != nil {
		return nil, err
	}
	var env []string
	if p.env != nil {
		if env, err = p.env(ctx); err != nil {
			return nil, err
		}
	}
	me, err := acp.Start(ctx, acp.Options{Command: command, Dir: p.home, Env: env,
		Update: p.update, Ask: p.ask})
	if err != nil {
		return nil, p.say(err, "")
	}
	p.mu.Lock()
	p.conn, p.with, p.signedOut = me, now, !me.SignedIn
	p.mu.Unlock()
	return me, nil
}

func (p *Program) busy() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, k := range p.convs {
		if k.running {
			return true
		}
	}
	return false
}

// say puts a problem in the owner's words.
func (p *Program) say(err error, dir string) error {
	switch {
	case errors.Is(err, acp.ErrSignIn):
		p.mu.Lock()
		p.signedOut = true
		p.mu.Unlock()
		return fmt.Errorf("%s isn't signed in on this Mac", p.name)
	case errors.Is(err, acp.ErrTrust):
		return fmt.Errorf("%s doesn't trust the folder %s yet: %s", p.name, dir, p.trust)
	case errors.Is(err, acp.ErrElsewhere):
		return fmt.Errorf("it is open in another %s window. Go on there, or close it there first", p.name)
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New(p.name + " didn't answer in time")
	}
	return fmt.Errorf("%s: %w", p.name, err)
}

// ---- the list

func (p *Program) list(ctx context.Context) ([]row, error) {
	p.listing.Lock()
	defer p.listing.Unlock()
	p.mu.Lock()
	age, rows, bad, wait := p.now().Sub(p.at), p.rows, p.bad, fresh
	if bad != nil || p.signedOut {
		wait = again
	}
	never, out := p.at.IsZero(), p.signedOut
	p.mu.Unlock()
	if !never && age < wait {
		if out {
			return nil, p.say(acp.ErrSignIn, "")
		}
		if bad != nil && rows == nil {
			return nil, bad
		}
		return p.states(rows), nil
	}
	// Nobody waits long for it, but it goes on: the next one to ask gets it.
	p.mu.Lock()
	done := p.reading
	if done == nil {
		done = make(chan struct{})
		p.reading = done
		go p.reads(done)
	}
	p.mu.Unlock()
	select {
	case <-done:
	case <-ctx.Done():
	case <-time.After(slow):
	}
	p.mu.Lock()
	out, rows, bad, still := p.signedOut, p.rows, p.bad, p.reading != nil
	p.mu.Unlock()
	switch {
	case out:
		return nil, p.say(acp.ErrSignIn, "")
	case rows != nil:
		return p.states(rows), nil
	case still:
		return nil, fmt.Errorf("%s is still starting", p.name)
	}
	return nil, bad
}

func (p *Program) reads(done chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), starts)
	defer cancel()
	got, err := p.read(ctx)
	p.mu.Lock()
	p.reading = nil
	defer close(done)
	p.at, p.bad = p.now(), err
	if err == nil {
		p.rows = got
		for _, r := range got {
			p.ids[r.Name] = r.id
		}
	}
	out, c := p.signedOut, p.conn
	p.mu.Unlock()
	p.release(c)
	if out && c != nil { // the owner may sign in meanwhile; only a new process sees that
		c.Stop()
	}
}

// release closes what wasn't used for a while.
func (p *Program) release(c *acp.Conn) {
	if c == nil || !c.Can.Close {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, k := range p.convs {
		if k.on == c && !k.running && p.now().Sub(k.active) > letGo && p.now().Sub(k.looked) > letGo {
			k.on = nil
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), slow)
				defer cancel()
				_ = c.Close(ctx, id)
			}()
		}
	}
}

func (p *Program) read(ctx context.Context) ([]row, error) {
	c, err := p.connect(ctx)
	if err != nil {
		return nil, err
	}
	all, err := c.List(ctx, "")
	if err != nil {
		return nil, p.say(err, "")
	}
	names := p.names()
	p.mu.Lock()
	defer p.mu.Unlock()
	listed := map[string]bool{}
	for _, s := range all {
		listed[s.ID] = true
		k := p.convs[s.ID]
		if k == nil || k.running {
			continue
		}
		if !k.mine && !k.saved.IsZero() && s.Updated.After(k.saved) {
			k.on = nil // something else wrote in it: read it again before going on, or that would be lost
		}
		k.mine, k.saved = false, s.Updated
	}
	for id, k := range p.convs { // only just started
		if !listed[id] && k.on == c {
			all = append(all, acp.Session{ID: id, Dir: k.cwd, Updated: k.active})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Updated.After(all[j].Updated) })
	rows, named, dirs := []row{}, map[string]int{}, map[string]string{}
	for _, s := range all {
		k := p.convs[s.ID]
		if s.ID == "" || s.Dir == "" || p.leftOut(s.Dir) || p.not != nil && p.not(s.ID) || k == nil && (len(rows) >= most || p.now().Sub(s.Updated) > keepFor) {
			continue
		}
		title := s.Title
		if k != nil && k.title != "" {
			title = k.title
		}
		if n := names[s.ID]; n != "" {
			title = n
		}
		name := clean(title)
		if name == "" {
			name = "session " + short(s.ID)
		}
		named[name]++
		cwd := here.Real(s.Dir)
		dir := here.Project(cwd, p.home)
		dirs[dir] = ""
		r := row{id: s.ID, cwd: cwd, dir: dir, Session: session.Session{Name: name, Worktree: here.IsWorktree(cwd, p.home), Started: s.Updated, Active: s.Updated}}
		rows = append(rows, r)
	}
	here.NameDirs(dirs, p.home)
	for i := range rows {
		rows[i].Workspace = dirs[rows[i].dir]
		if named[rows[i].Name] > 1 {
			rows[i].Name += " " + short(rows[i].id)
		}
	}
	return rows, nil
}

// states puts what is known here on the list.
func (p *Program) states(rows []row) []row {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := slices.Clone(rows)
	asks := p.asked()
	for i := range out {
		r := &out[i]
		r.State = session.Asleep
		if p.auto {
			r.Asks, r.CanAsk = mode(asks, r.id), canAsk
		}
		k := p.convs[r.id]
		if k == nil || k.on == nil {
			continue
		}
		r.Model, r.Answered = k.model, k.answered
		if !k.started.IsZero() {
			r.Started = k.started
		}
		if k.active.After(r.Active) {
			r.Active = k.active
		}
		switch {
		case len(k.asks) > 0:
			r.State, r.Ask = string(v1.SessionNeedsYou), question(k.asks[0].Tool)
		case k.running:
			r.State = string(v1.SessionRunning)
		default:
			r.State = string(v1.SessionIdle)
		}
		if n := len(k.plan); n > 0 && k.running {
			done := 0
			for _, s := range k.plan {
				if s.Status == "completed" {
					done++
				} else if s.Status == "in_progress" {
					r.Note = s.Text
				}
			}
			r.Count = &session.Count{Done: done, Total: n}
		}
	}
	return out
}

// has: it is one of those listed here.
func (p *Program) has(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.ContainsFunc(p.rows, func(r row) bool { return r.id == id })
}

func (p *Program) leftOut(dir string) bool {
	return slices.ContainsFunc(p.temp, func(t string) bool { return here.Within(dir, t) })
}

// clean is a name as an address can have it: "/" separates its parts.
func clean(name string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(name, "/", "-")), " ")
}

func short(id string) string { return id[:min(4, len(id))] }

func (p *Program) find(ctx context.Context, name string) (row, error) {
	rows, err := p.list(ctx)
	if err != nil {
		return row{}, err
	}
	p.mu.Lock()
	id := p.ids[name]
	p.mu.Unlock()
	for _, by := range []func(row) bool{func(r row) bool { return r.Name == name }, func(r row) bool { return id != "" && r.id == id }} {
		if i := slices.IndexFunc(rows, by); i >= 0 {
			return rows[i], nil
		}
	}
	return row{}, fmt.Errorf("%s has no session %q here", p.name, name)
}

// stale has the next list asked for anew.
func (p *Program) stale() { p.at = time.Time{} }

// names are those given here: the protocol can't rename a conversation.
func (p *Program) names() map[string]string {
	out := map[string]string{}
	if b, err := os.ReadFile(p.namesFile()); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func (p *Program) namesFile() string { return filepath.Join(p.dir, "names.json") }

func (p *Program) callIt(id, name string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	all := p.names()
	all[id] = name
	p.stale()
	return here.Keep(p.namesFile(), all)
}

// ---- one conversation

// opened has the program open it, and reads what was said in it, unless that was done.
func (p *Program) opened(ctx context.Context, r row) (*acp.Conn, *conv, error) {
	p.mu.Lock()
	k := p.convs[r.id]
	if k == nil {
		k = &conv{id: r.id, cwd: r.cwd, saved: r.Active}
		p.convs[r.id] = k
	}
	p.mu.Unlock()
	k.opening.Lock()
	defer k.opening.Unlock()
	ctx, cancel := context.WithTimeout(ctx, openWait)
	defer cancel()
	c, err := p.connect(ctx)
	if err != nil {
		return nil, nil, err
	}
	p.mu.Lock()
	has := k.on == c
	if !has {
		k.msgs, k.tools, k.atWork, k.plan, k.open = nil, map[string]int{}, nil, nil, false
	}
	p.mu.Unlock()
	if has {
		return c, k, nil
	}
	s, err := c.Load(ctx, r.id, r.cwd)
	if err != nil {
		return nil, nil, p.say(err, r.cwd)
	}
	auto := p.settle(ctx, c, r.id, r.cwd)
	p.mu.Lock()
	k.auto, k.strict = auto, false
	k.on, k.atWork, k.open = c, nil, false
	p.chosen(k, s)
	p.mu.Unlock()
	return c, k, nil
}

// chosen notes a conversation's settings. With mu held.
func (p *Program) chosen(k *conv, s acp.Settings) {
	if len(s) > 0 {
		p.settings, k.model = s, modelOf(s)
	}
}

func (p *Program) update(u acp.Update) {
	p.mu.Lock()
	defer p.mu.Unlock()
	k := p.convs[u.Session]
	if k == nil {
		return
	}
	if !u.Past {
		k.active = p.now()
	}
	switch u.Kind {
	case acp.User:
		p.add(k, session.RoleYou, pictures.Detach(u.Text), u.Past)
	case acp.Said:
		if n := len(k.msgs) - 1; k.open && n >= 0 && k.msgs[n].Role == session.RoleAgent {
			k.msgs[n].Text += u.Text
			return
		}
		p.add(k, session.RoleAgent, u.Text, u.Past)
		k.open = true
	case acp.ToolUse:
		i, had := k.tools[u.Tool.ID]
		line := toolLine(u.Tool)
		if !had {
			if line == "" {
				return
			}
			p.add(k, session.RoleTool, line, u.Past)
			i = len(k.msgs) - 1
			k.tools[u.Tool.ID] = i
		} else if line != "" && u.Tool.Input != nil {
			k.msgs[i].Text = line
		}
		k.open = false
		k.atWork = slices.DeleteFunc(k.atWork, func(id string) bool { return id == u.Tool.ID })
		if s := u.Tool.Status; s == "pending" || s == "in_progress" {
			k.atWork = append(k.atWork, u.Tool.ID)
		}
	case acp.Plan:
		if !u.Merge {
			k.plan = nil
		}
		for _, s := range u.Steps {
			if i := slices.IndexFunc(k.plan, func(x acp.Step) bool { return s.ID != "" && x.ID == s.ID }); i >= 0 {
				if s.Text == "" {
					s.Text = k.plan[i].Text
				}
				k.plan[i] = s
			} else {
				k.plan = append(k.plan, s)
			}
		}
	case acp.Titled:
		k.title = u.Text
		p.stale()
	case acp.Settled:
		p.chosen(k, u.Settings)
	}
}

func (p *Program) add(k *conv, role, text string, past bool) {
	m := session.Message{ID: fmt.Sprintf("%s-%d", short(k.id), len(k.msgs)), Role: role, Text: text}
	if !past {
		m.At = p.now().Format(time.RFC3339)
	}
	k.msgs, k.open = append(k.msgs, m), false
}

func (p *Program) ask(ctx context.Context, a acp.Ask) string {
	q := &ask{Ask: a, answer: make(chan string, 1)}
	p.mu.Lock()
	k := p.convs[a.Session]
	if k == nil {
		p.mu.Unlock()
		return ""
	}
	k.asks = append(k.asks, q)
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		k.asks = slices.DeleteFunc(k.asks, func(x *ask) bool { return x == q })
		p.mu.Unlock()
	}()
	select {
	case id := <-q.answer:
		return id
	case <-ctx.Done():
		return ""
	}
}

// begin starts a turn with text, when none is under way. With mu held.
func (p *Program) begin(c *acp.Conn, k *conv, text string) {
	p.add(k, session.RoleYou, text, false)
	k.running, k.mine, k.active, k.answered, k.atWork = true, true, p.now(), time.Time{}, nil
	if k.started.IsZero() {
		k.started = p.now()
	}
	ctx, stop := context.WithCancel(context.Background())
	k.stop, k.now = stop, false
	go p.run(ctx, c, k, text)
}

func (p *Program) run(ctx context.Context, c *acp.Conn, k *conv, text string) {
	var pics []acp.Picture
	if c.Can.Pictures {
		said, found := pictures.Attach(p.pictures(), text)
		for _, x := range found {
			pics = append(pics, acp.Picture{Type: x.Mime, Data: x.Data})
		}
		text = said
	}
	why, err := c.Prompt(ctx, k.id, text, pics...)
	p.reopen(c, k)
	if ctx.Err() != nil && why == acp.Cancelled {
		err = nil
	}
	if err != nil {
		err = p.say(err, k.cwd)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	k.stop()
	k.running, k.open, k.atWork, k.plan, k.mine = false, false, nil, nil, true
	p.stale()
	if err != nil {
		k.later = nil // they stay unsent, and it says so
		p.add(k, session.RoleNote, "The turn ended early. "+err.Error(), false)
		k.on = nil // read it again: what was kept of it is what counts
		return
	}
	switch why {
	case acp.Done:
		k.answered = p.now()
	case acp.Cancelled:
		if k.now {
			break
		}
		p.add(k, session.RoleNote, "Stopped.", false)
	default:
		p.add(k, session.RoleNote, p.name+" ended the turn: "+strings.ReplaceAll(why, "_", " ")+".", false)
	}
	if len(k.later) > 0 && (why != acp.Cancelled || k.now) {
		next := k.later[0]
		k.later = k.later[1:]
		p.begin(c, k, next)
	}
}
