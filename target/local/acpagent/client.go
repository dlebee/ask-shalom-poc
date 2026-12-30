package acpagent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dlebee/ask-shalom-poc/acp"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

type client struct{ p *Program }

func (c *client) Close() error { return nil } // the process goes on for the next one

// Starts implements target.Starter.
func (c *client) Starts() bool { return true }

func (c *client) List(ctx context.Context) ([]session.Session, error) {
	rows, err := c.p.list(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]session.Session, len(rows))
	for i, r := range rows {
		out[i] = r.Session
	}
	return out, nil
}

func (c *client) Panes(ctx context.Context) ([]session.Pane, error) {
	list, err := c.List(ctx)
	out := make([]session.Pane, len(list))
	for i, s := range list {
		out[i] = session.Pane{Name: s.Name, State: s.State, Title: s.Name, Message: s.Ask}
	}
	return out, err
}

// Workspaces are the folders its sessions work in, and those of the program next to it, to start in.
func (c *client) Workspaces(ctx context.Context) ([]session.Workspace, error) {
	rows, err := c.p.list(ctx)
	if err != nil {
		return nil, err
	}
	out, seen := []session.Workspace{}, map[string]bool{}
	add := func(name, dir, repo string) {
		if !seen[dir] && !slices.ContainsFunc(out, func(w session.Workspace) bool { return w.Name == name }) {
			seen[dir] = true
			out = append(out, session.Workspace{Name: name, Path: dir, Repo: repo})
		}
	}
	for _, r := range rows {
		if !seen[r.dir] {
			add(r.Workspace, r.dir, here.Origin(r.dir))
		}
	}
	if c.p.near != nil {
		for _, w := range c.p.near(ctx) {
			add(w.Name, w.Path, w.Repo)
		}
	}
	return out, nil
}

func (c *client) AddWorkspace(context.Context, session.WorkspaceRequest) (session.Workspace, error) {
	return session.Workspace{}, errors.New("start a session in the folder, by its path: it shows up by itself then")
}

// folder is where a new session works: a workspace's name, or any folder's path.
func (c *client) folder(ctx context.Context, name string) (string, error) {
	path := name
	switch rest, ok := strings.CutPrefix(name, "~/"); {
	case ok:
		path = filepath.Join(c.p.home, rest)
	case filepath.IsAbs(name):
	case name == "" || name == session.DefaultWorkspace || name == "~":
		return c.p.home, nil
	default:
		all, err := c.Workspaces(ctx)
		if err != nil {
			return "", err
		}
		i := slices.IndexFunc(all, func(w session.Workspace) bool { return w.Name == name })
		if i < 0 {
			return "", fmt.Errorf("no folder %q is known here: say its whole path", name)
		}
		path = all[i].Path
	}
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		return "", fmt.Errorf("there is no folder %s", path)
	}
	return here.Real(path), nil
}

func (c *client) Start(ctx context.Context, req session.StartRequest) (session.Session, error) {
	var none session.Session
	dir, err := c.folder(ctx, req.Workspace)
	if err != nil {
		return none, err
	}
	if c.p.leftOut(dir) {
		return none, errors.New("sessions in temporary folders aren't shown, so none is started there")
	}
	ctx, cancel := context.WithTimeout(ctx, openWait)
	defer cancel()
	conn, err := c.p.connect(ctx)
	if err != nil {
		return none, err
	}
	id, s, err := conn.New(ctx, dir)
	if err != nil {
		return none, c.p.say(err, dir)
	}
	k := &conv{id: id, cwd: dir, on: conn, tools: map[string]int{}, started: c.p.now(), active: c.p.now(), mine: true}
	c.p.mu.Lock()
	c.p.convs[id] = k
	c.p.chosen(k, s)
	c.p.mu.Unlock()
	if name := clean(req.Name); name != "" {
		if err := c.p.callIt(id, name); err != nil {
			return none, err
		}
	}
	if req.Pick != nil {
		if err := c.pick(ctx, conn, k, *req.Pick); err != nil {
			return none, err
		}
	}
	c.p.mu.Lock()
	if text := strings.TrimSpace(req.Prompt); text != "" {
		c.p.begin(conn, k, text)
	}
	c.p.stale()
	c.p.mu.Unlock()
	rows, err := c.p.list(ctx)
	if err != nil {
		return none, err
	}
	for _, r := range rows {
		if r.id == id {
			return r.Session, nil
		}
	}
	return none, errors.New("it is started, but " + c.p.name + " doesn't list it")
}

// give sends text now, or keeps it until the turn under way is over. Neither program can be told something at its next
// step: a message in the middle ends what it is doing, so only SendNow does that.
func (c *client) give(ctx context.Context, name, text string, now bool) error {
	if text = strings.TrimSpace(text); text == "" {
		return errors.New("nothing to send")
	}
	r, err := c.p.find(ctx, name)
	if err != nil {
		return err
	}
	conn, k, err := c.p.opened(ctx, r)
	if err != nil {
		return fmt.Errorf("not sent: %w", err)
	}
	c.p.mu.Lock()
	defer c.p.mu.Unlock()
	if k.running && !now {
		if len(k.asks) > 0 {
			return fmt.Errorf("not sent: %s is asking you something. Answer it first", r.Name)
		}
		k.later = append(k.later, text)
		return nil
	}
	if now {
		if i := slices.Index(k.later, text); i >= 0 {
			k.later = slices.Delete(k.later, i, i+1)
		}
	}
	if k.running { // Cursor would end the turn by it, Grok would let it wait: end that first, then it goes
		k.later, k.now = append([]string{text}, k.later...), true
		k.stop()
		return nil
	}
	c.p.begin(conn, k, text)
	return nil
}

func (c *client) Send(ctx context.Context, name, text string) error {
	return c.give(ctx, name, text, false)
}

// SendLater and SendNow implement target.Later.
func (c *client) SendLater(ctx context.Context, name, text string) error {
	return c.give(ctx, name, text, false)
}

func (c *client) SendNow(ctx context.Context, name, text string) error {
	return c.give(ctx, name, text, true)
}

// Stop ends what it is doing; the session stays. What was to be sent after it isn't.
func (c *client) Stop(ctx context.Context, name string) error {
	r, err := c.p.find(ctx, name)
	if err != nil {
		return err
	}
	c.p.mu.Lock()
	defer c.p.mu.Unlock()
	k := c.p.convs[r.id]
	if k == nil || !k.running {
		return fmt.Errorf("%s isn't doing anything", r.Name)
	}
	k.later, k.now = nil, false
	k.stop()
	return nil
}

// Answer gives leave once, or refuses. It never gives it for good: that is for the program's own settings.
func (c *client) Answer(ctx context.Context, name string, approve bool) error {
	r, err := c.p.find(ctx, name)
	if err != nil {
		return err
	}
	c.p.mu.Lock()
	defer c.p.mu.Unlock()
	k := c.p.convs[r.id]
	if k == nil || len(k.asks) == 0 {
		return fmt.Errorf("%s isn't asking anything now", r.Name)
	}
	q, kind := k.asks[0], "reject_once"
	if approve {
		kind = "allow_once"
	}
	i := slices.IndexFunc(q.Options, func(o acp.Option) bool { return o.Kind == kind })
	id := ""
	if i >= 0 {
		id = q.Options[i].ID
	} else if approve {
		return errors.New("it can't be allowed just this once from here: answer in " + c.p.name)
	}
	k.asks = k.asks[1:]
	q.answer <- id
	return nil
}

func (c *client) Output(context.Context, string, int) (session.Output, error) {
	return session.Output{}, errors.New("this session has no screen: here you can read its conversation")
}

func (c *client) Chat(ctx context.Context, name string) (session.Chat, error) {
	r, err := c.p.find(ctx, name)
	if err != nil {
		return session.Chat{}, err
	}
	_, k, err := c.p.opened(ctx, r)
	if err != nil {
		return session.Chat{}, err
	}
	c.p.mu.Lock()
	defer c.p.mu.Unlock()
	k.looked = c.p.now()
	out := session.Chat{Available: true, Messages: append([]session.Message{}, k.msgs...)}
	for _, id := range k.atWork {
		if i, ok := k.tools[id]; ok {
			out.Steps = append(out.Steps, k.msgs[i].Text)
		}
	}
	for _, t := range k.later {
		out.Sent = append(out.Sent, session.Sent{Text: t, Later: true})
	}
	if n := len(k.plan); n > 0 {
		out.Plan = &session.Plan{Total: n}
		for _, s := range k.plan {
			switch s.Status {
			case "completed":
				out.Plan.Done++
			case "in_progress":
				out.Plan.Now = s.Text
			}
		}
	}
	return out, nil
}

// Models are the ones a conversation can have, known once one was opened.
func (c *client) Models(context.Context) ([]session.Model, error) {
	c.p.mu.Lock()
	defer c.p.mu.Unlock()
	m := c.p.settings.Get("model")
	if m == nil {
		return nil, nil
	}
	var efforts []string
	if e := c.p.settings.Get(effortID); e != nil {
		for _, x := range e.Choices {
			efforts = append(efforts, x.Value)
		}
	}
	out := make([]session.Model, len(m.Choices))
	for i, x := range m.Choices {
		out[i] = session.Model{ID: x.Value, Name: x.Name, Default: x.Value == m.Value, Efforts: efforts}
		if f := inName.FindStringSubmatch(x.Value); f != nil {
			out[i].Name += " (" + f[1] + ")"
		}
	}
	return out, nil
}

func (c *client) SetModel(ctx context.Context, name string, pick session.ModelPick) error {
	r, err := c.p.find(ctx, name)
	if err != nil {
		return err
	}
	conn, k, err := c.p.opened(ctx, r)
	if err != nil {
		return err
	}
	return c.pick(ctx, conn, k, pick)
}

func (c *client) pick(ctx context.Context, conn *acp.Conn, k *conv, pick session.ModelPick) error {
	set := func(id, value string) error {
		s, err := conn.Set(ctx, k.id, id, value)
		if err != nil {
			return c.p.say(err, k.cwd)
		}
		c.p.mu.Lock()
		c.p.chosen(k, s)
		c.p.mu.Unlock()
		return nil
	}
	if pick.Model != "" {
		if err := set("model", pick.Model); err != nil {
			return err
		}
	}
	if pick.Effort != "" {
		return set(effortID, pick.Effort)
	}
	return nil
}

// Folder implements target.Folders.
func (c *client) Folder(ctx context.Context, name string) (string, error) {
	r, err := c.p.find(ctx, name)
	return r.cwd, err
}

// Rename gives it a name in Ask Shalom only: the program can't be told.
func (c *client) Rename(ctx context.Context, name, to string) (string, error) {
	r, err := c.p.find(ctx, name)
	if err != nil {
		return "", err
	}
	if to = clean(to); to == "" {
		return "", errors.New("say what to call it")
	}
	if err := c.p.callIt(r.id, to); err != nil {
		return "", err
	}
	rows, err := c.p.list(ctx)
	for _, x := range rows {
		if x.id == r.id {
			return x.Name, nil
		}
	}
	return to, err
}

// ReadHere reads a file for the owner to look at. Whoever calls it has checked that the session mentions it.
func (c *client) ReadHere(ctx context.Context, name, path string, limit int) (string, []byte, error) {
	r, err := c.p.find(ctx, name)
	if err != nil {
		return "", nil, err
	}
	return here.Read(c.p.home, []string{r.cwd, r.dir}, path, limit)
}
