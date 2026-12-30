package codex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/pictures"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

type client struct{ c *codex }

func (c *client) Close() error { return nil }

// Starts implements target.Starter.
func (c *client) Starts() bool { return true }

func (c *client) List(ctx context.Context) ([]session.Session, error) {
	rows, err := c.c.list(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]session.Session, len(rows))
	for i, r := range rows {
		out[i] = r.Session
	}
	return out, nil
}

// Workspaces are the folders its sessions work in.
func (c *client) Workspaces(ctx context.Context) ([]session.Workspace, error) {
	rows, err := c.c.list(ctx)
	if err != nil {
		return nil, err
	}
	out, seen := []session.Workspace{}, map[string]bool{}
	for _, r := range rows {
		if !seen[r.dir] {
			seen[r.dir] = true
			out = append(out, session.Workspace{Name: r.Workspace, Path: r.dir, Repo: here.Origin(r.dir)})
		}
	}
	return out, nil
}

func (c *client) AddWorkspace(context.Context, session.WorkspaceRequest) (session.Workspace, error) {
	return session.Workspace{}, errors.New("start a session in the folder, by its path: it shows up by itself then")
}

// folder is where a new session works: a workspace's name, or any folder's path.
func (c *client) folder(ctx context.Context, name string) (string, error) {
	path := ""
	switch rest, ok := strings.CutPrefix(name, "~/"); {
	case ok:
		path = filepath.Join(c.c.home, rest)
	case filepath.IsAbs(name):
		path = filepath.Clean(name)
	case name == "" || name == session.DefaultWorkspace || name == "~":
		return c.c.home, nil
	default:
		all, err := c.Workspaces(ctx)
		if err != nil {
			return "", err
		}
		i := slices.IndexFunc(all, func(w session.Workspace) bool { return w.Name == name })
		if i < 0 {
			return "", fmt.Errorf("ChatGPT has no session in a folder %q yet: say its whole path", name)
		}
		path = all[i].Path
	}
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		return "", fmt.Errorf("there is no folder %s", path)
	}
	return path, nil
}

// Start begins one, with the permissions the owner's own Codex settings give.
func (c *client) Start(ctx context.Context, req session.StartRequest) (session.Session, error) {
	none, name := session.Session{}, strings.Join(strings.Fields(strings.ReplaceAll(req.Name, "/", "-")), " ")
	if strings.TrimSpace(req.Prompt) == "" {
		return none, errors.New("say what it should do first: Codex keeps no session without a message")
	}
	dir, err := c.folder(ctx, req.Workspace)
	if err != nil {
		return none, err
	}
	p := map[string]any{"cwd": dir}
	if req.Pick != nil {
		if err := c.fits(ctx, *req.Pick); err != nil {
			return none, err
		}
		p["model"] = req.Pick.Model
	}
	var got struct {
		Thread thread
		Model  string
		Effort string `json:"reasoningEffort"`
	}
	if err := c.c.ask(ctx, "thread/start", p, &got); err != nil {
		return none, err
	}
	t := got.Thread
	t.Model, t.Effort = got.Model, got.Effort
	if name != "" {
		if err := c.c.ask(ctx, "thread/name/set", map[string]any{"threadId": t.ID, "name": name}, nil); err != nil {
			return none, err
		}
		t.Name = name
	}
	if t.Preview == "" {
		t.Preview = req.Prompt
	}
	c.c.mu.Lock()
	l := c.c.of(t.ID)
	l.thread, l.pick = &t, req.Pick
	c.c.mu.Unlock()
	l.op.Lock()
	err = c.turn(ctx, t.ID, l, req.Prompt)
	l.op.Unlock()
	if err != nil {
		return none, err
	}
	rows, err := c.c.list(ctx)
	if err != nil {
		return none, err
	}
	for _, r := range rows {
		if r.id == t.ID {
			return r.Session, nil
		}
	}
	return none, errors.New("it is started, but in a temporary folder, and those aren't shown")
}

// Send gives a session the user's words, at its next step when it is at work.
func (c *client) Send(ctx context.Context, name, text string) error {
	if text = strings.TrimSpace(text); text == "" {
		return errors.New("nothing to send")
	}
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	c.c.mu.Lock()
	l := c.c.of(r.id)
	c.c.mu.Unlock()
	l.op.Lock()
	defer l.op.Unlock()
	c.c.mu.Lock()
	turn, asks := l.turn, len(l.asks)
	c.c.mu.Unlock()
	if asks > 0 {
		return fmt.Errorf("not sent: %s is asking you something. Answer it first", r.Name)
	}
	if turn != "" {
		err := c.c.ask(ctx, "turn/steer", map[string]any{"threadId": r.id, "expectedTurnId": turn, "input": c.input(text)}, nil)
		if err == nil {
			return nil
		}
		c.c.mu.Lock()
		still := l.turn == turn
		c.c.mu.Unlock()
		if still {
			return fmt.Errorf("not sent: %w", err)
		} // else it was done just then
	}
	// Nothing about permissions: it goes on with those it has.
	if err := c.c.ask(ctx, "thread/resume", map[string]any{"threadId": r.id, "excludeTurns": true}, nil); err != nil {
		if strings.Contains(err.Error(), "active writer") {
			c.c.mu.Lock()
			l.elsewhere = time.Now()
			c.c.stale()
			c.c.mu.Unlock()
			return fmt.Errorf("not sent: %s is open in the ChatGPT app or in a terminal. Write to it there, or close it there and wait a minute", r.Name)
		}
		return fmt.Errorf("not sent: %w", err)
	}
	return c.turn(ctx, r.id, l, text)
}

// SendLater implements target.Later: it waits until the session is done with what it is doing here.
func (c *client) SendLater(ctx context.Context, name, text string) error {
	if text = strings.TrimSpace(text); text == "" {
		return errors.New("nothing to send")
	}
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	c.c.mu.Lock()
	l := c.c.of(r.id)
	if l.atWork() {
		l.later = append(l.later, text)
		c.c.mu.Unlock()
		return nil
	}
	c.c.mu.Unlock()
	return c.Send(ctx, name, text)
}

// SendNow implements target.Later. One that it has come to meanwhile is as good.
func (c *client) SendNow(ctx context.Context, name, text string) error {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	c.c.mu.Lock()
	l := c.c.of(r.id)
	i := slices.Index(l.later, text)
	if i >= 0 {
		l.later = slices.Delete(l.later, i, i+1)
	}
	c.c.mu.Unlock()
	if i < 0 {
		return nil
	}
	if err := c.Send(ctx, name, text); err != nil {
		c.c.mu.Lock()
		l.later = append(l.later, text)
		c.c.mu.Unlock()
		return err
	}
	return nil
}

// turn has it begin with text. l.op is held.
func (c *client) turn(ctx context.Context, id string, l *live, text string) error {
	p := map[string]any{"threadId": id, "input": c.input(text)}
	c.c.mu.Lock()
	l.sending, l.elsewhere, l.why, l.answered = true, time.Time{}, "", time.Time{}
	pick := l.pick
	if pick != nil {
		p["model"] = pick.Model
		if pick.Effort != "" {
			p["effort"] = pick.Effort
		}
	}
	c.c.stale()
	c.c.mu.Unlock()
	err := c.c.ask(ctx, "turn/start", p, nil)
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	if err != nil {
		l.sending = false
		c.c.stale()
		return fmt.Errorf("not sent: %w", err)
	}
	if l.pick == pick { // it is the session's own from now on
		l.pick = nil
	}
	return nil
}

// input is a message, with the pictures it names.
func (c *client) input(text string) []map[string]any {
	in := []map[string]any{{"type": "text", "text": text, "text_elements": []any{}}}
	for _, p := range pictures.In(text) {
		if _, _, err := pictures.OpenIn(c.c.pics, p); err == nil {
			in = append(in, map[string]any{"type": "localImage", "path": p})
		}
	}
	return in
}

// Stop ends what a session is doing. The session itself stays.
func (c *client) Stop(ctx context.Context, name string) error {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	c.c.mu.Lock()
	turn := ""
	if l := c.c.live[r.id]; l != nil {
		turn = l.turn
	}
	c.c.mu.Unlock()
	if turn == "" {
		return fmt.Errorf("%s isn't at work here", r.Name)
	}
	return c.c.ask(ctx, "turn/interrupt", map[string]any{"threadId": r.id, "turnId": turn}, nil)
}

// Answer is the owner's yes or no to what Codex asks: just this once.
func (c *client) Answer(ctx context.Context, name string, approve bool) error {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	l := c.c.live[r.id]
	if l == nil || len(l.asks) == 0 || c.c.srv == nil {
		return fmt.Errorf("%s isn't asking anything", r.Name)
	}
	a := l.asks[0]
	if a.text != r.Ask { // the owner saw another one
		return fmt.Errorf("%s asks something else by now", r.Name)
	}
	says := a.no
	if approve {
		says = a.yes
	}
	if err := c.c.srv.Reply(a.id, says); err != nil {
		return err
	}
	l.asks = l.asks[1:]
	c.c.stale()
	return nil
}

func (c *client) Output(context.Context, string, int) (session.Output, error) {
	return session.Output{}, errors.New("this session has no screen; here you can read its conversation")
}

func (c *client) Panes(ctx context.Context) ([]session.Pane, error) {
	rows, err := c.c.list(ctx)
	out := make([]session.Pane, len(rows))
	for i, r := range rows {
		out[i] = session.Pane{Name: r.Name, State: r.State, Title: r.Name, Message: r.Ask}
	}
	return out, err
}

// Models are the ones the owner's plan has.
func (c *client) Models(ctx context.Context) ([]session.Model, error) {
	var got struct {
		Data []struct {
			Model, DisplayName string
			Hidden, IsDefault  bool
			Efforts            []struct {
				Effort string `json:"reasoningEffort"`
			} `json:"supportedReasoningEfforts"`
		}
	}
	if err := c.c.ask(ctx, "model/list", map[string]any{}, &got); err != nil {
		return nil, err
	}
	out := []session.Model{}
	for _, m := range got.Data {
		if m.Hidden {
			continue
		}
		x := session.Model{ID: m.Model, Name: m.DisplayName, Default: m.IsDefault}
		for _, e := range m.Efforts {
			x.Efforts = append(x.Efforts, e.Effort)
		}
		out = append(out, x)
	}
	return out, nil
}

func (c *client) fits(ctx context.Context, pick session.ModelPick) error {
	all, err := c.Models(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(all, func(m session.Model) bool { return m.ID == pick.Model })
	if i < 0 {
		return fmt.Errorf("there is no model %q to pick here", pick.Model)
	}
	if e := all[i].Efforts; pick.Effort != "" && !slices.Contains(e, pick.Effort) {
		return fmt.Errorf("effort is one of %s", strings.Join(e, ", "))
	}
	return nil
}

// SetModel counts from the next message.
func (c *client) SetModel(ctx context.Context, name string, pick session.ModelPick) error {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	if r.Owner == session.InCodex {
		return fmt.Errorf("%s is open in ChatGPT: change its model there", r.Name)
	}
	if pick.Model == "" {
		pick.Model = r.model
	}
	if err := c.fits(ctx, pick); err != nil {
		return err
	}
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	c.c.of(r.id).pick = &pick
	c.c.stale()
	return nil
}

// Rename implements target.Renamer; it gets the name in ChatGPT too.
func (c *client) Rename(ctx context.Context, name, to string) (string, error) {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return "", err
	}
	if to = strings.Join(strings.Fields(strings.ReplaceAll(to, "/", "-")), " "); to == "" {
		return "", errors.New("it needs a name")
	}
	if err := c.c.ask(ctx, "thread/name/set", map[string]any{"threadId": r.id, "name": to}, nil); err != nil {
		return "", err
	}
	c.c.mu.Lock()
	if l := c.c.live[r.id]; l != nil && l.thread != nil {
		l.thread.Name = to
	}
	c.c.stale()
	c.c.mu.Unlock()
	rows, err := c.c.list(ctx)
	for _, x := range rows {
		if x.id == r.id {
			return x.Name, nil
		}
	}
	return to, err
}

// Folder implements target.Folders.
func (c *client) Folder(ctx context.Context, name string) (string, error) {
	r, err := c.c.find(ctx, name)
	return r.cwd, err
}

// ReadHere reads a file for the owner to look at. Whoever calls it has checked that the session mentions it.
func (c *client) ReadHere(ctx context.Context, name, path string, limit int) (string, []byte, error) {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return "", nil, err
	}
	return here.Read(c.c.home, []string{r.cwd, r.dir}, path, limit)
}

var (
	_ target.SessionClient = (*client)(nil)
	_ target.Renamer       = (*client)(nil)
	_ target.Folders       = (*client)(nil)
	_ target.Starter       = (*client)(nil)
	_ target.Later         = (*client)(nil)
)
