// Package acp talks to a coding agent's program over the Agent Client Protocol: JSON-RPC, one message a line, on its
// stdin and stdout. It serves `cursor-agent acp` and `grok agent stdio`, and leaves out what one of them lacks: ask Can
// first. It knows nothing of the rest of Ask Shalom.
//
// Two programs must not have the same conversation open to write: with Cursor's the one that saves last wins, and what
// was said through the other is lost, without an error.
package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	// ErrSignIn: the program isn't signed in. Its own sign-in is the owner's to do.
	ErrSignIn = errors.New("it isn't signed in on this computer")
	// ErrTrust: the owner hasn't said yet that the program may work in this folder.
	ErrTrust = errors.New("this folder isn't trusted yet")
	// ErrElsewhere: another program has this conversation open. Only Grok's says so.
	ErrElsewhere = errors.New("it is open in another program")
	// ErrCannot: this program, or this version of it, doesn't offer that.
	ErrCannot = errors.New("the program doesn't offer that")
	// ErrGone: the program has ended.
	ErrGone = errors.New("the program has ended")
)

// Cursor is Cursor's command. trust says the owner trusts the folder it is started in (Options.Dir), and only that one: any
// other they didn't trust in Cursor itself gives ErrTrust.
func Cursor(bin string, trust bool) []string {
	if trust {
		return []string{bin, "--trust", "acp"}
	}
	return []string{bin, "acp"}
}

// Grok is Grok Build's command.
func Grok(bin string) []string { return []string{bin, "--no-auto-update", "agent", "stdio"} }

type Options struct {
	Command []string
	Dir     string   // where the program starts; each conversation has a folder of its own
	Env     []string // nil: this program's

	// Update is told what happens, in order. It must return soon and not call the Conn: nothing is read meanwhile.
	Update func(Update)
	// Ask is a question of the program: the ID of the option chosen, or "" for none, which refuses. It may take as
	// long as the owner does; ctx ends when the answer isn't needed any more. nil refuses everything.
	Ask func(ctx context.Context, a Ask) string
}

// Can is what the program says it offers.
type Can struct {
	List, Load, Resume, Close, Pictures bool
}

type Conn struct {
	Can Can

	// SignedIn: as far as it says so in its greeting. Cursor's says so only when a conversation is started.
	SignedIn bool

	o    Options
	cmd  *exec.Cmd
	in   io.WriteCloser
	gone chan struct{}
	over context.Context // ends with the program
	end  context.CancelFunc
	errs tail

	patience time.Duration // how long the end of a cancelled turn is waited for

	writing sync.Mutex // one line at a time

	mu      sync.Mutex
	n       int
	wait    map[int]chan message
	loading map[string]bool  // conversations being read back
	turns   map[string]*turn // the turn under way in each
}

type turn struct {
	ctx  context.Context
	stop context.CancelFunc
	off  atomic.Bool // cancelled, or about to be
}

type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *Error          `json:"error"`
}

// Error is the program's own.
type Error struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (e *Error) Error() string {
	var text string
	var more struct{ Message string }
	if json.Unmarshal(e.Data, &text) != nil && json.Unmarshal(e.Data, &more) == nil {
		text = more.Message
	}
	if text == "" || strings.Contains(e.Message, text) {
		return e.Message
	}
	return e.Message + ": " + text
}

func (e *Error) Is(target error) bool {
	switch target {
	case ErrSignIn:
		return e.Code == -32000
	case ErrTrust:
		return strings.Contains(e.Message, "Workspace Trust Required")
	case ErrElsewhere:
		return strings.Contains(string(e.Data), "held_by_other_process")
	case ErrCannot:
		return e.Code == -32601
	}
	return false
}

// Start runs the program and greets it. ctx is for the greeting; Stop ends the program.
func Start(ctx context.Context, o Options) (*Conn, error) {
	if len(o.Command) == 0 {
		return nil, errors.New("acp: no command")
	}
	c := &Conn{o: o, patience: 10 * time.Second, gone: make(chan struct{}), wait: map[int]chan message{}, loading: map[string]bool{}, turns: map[string]*turn{}}
	c.over, c.end = context.WithCancel(context.Background())
	c.cmd = exec.Command(o.Command[0], o.Command[1:]...)
	c.cmd.Dir, c.cmd.Env, c.cmd.Stderr, c.cmd.WaitDelay = o.Dir, o.Env, &c.errs, time.Second
	var err error
	if c.in, err = c.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := c.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := c.cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		c.read(out)
		_ = c.cmd.Process.Kill() // it talks to nobody any more
		_ = c.cmd.Wait()
		c.end()
		close(c.gone)
	}()
	if err := c.greet(ctx); err != nil {
		c.Stop()
		return nil, err
	}
	c.mind()
	return c, nil
}

func (c *Conn) greet(ctx context.Context) error {
	var v struct {
		Version int `json:"protocolVersion"`
		Agent   struct {
			Load   bool `json:"loadSession"`
			Prompt struct {
				Image bool `json:"image"`
			} `json:"promptCapabilities"`
			// Each is {} when offered.
			Session struct{ List, Resume, Close *struct{} } `json:"sessionCapabilities"`
		} `json:"agentCapabilities"`
		Auth []struct {
			ID string `json:"id"`
		} `json:"authMethods"`
	}
	// It uses files and a shell by itself, under its own rules.
	if err := c.call(ctx, "initialize", obj{"protocolVersion": 1, "clientInfo": obj{"name": "ask-shalom", "version": "1"},
		"clientCapabilities": obj{"fs": obj{"readTextFile": false, "writeTextFile": false}, "terminal": false}}, &v); err != nil {
		return err
	}
	if v.Version != 1 {
		return fmt.Errorf("it speaks version %d of the protocol, not 1", v.Version)
	}
	a := v.Agent
	c.Can = Can{List: a.Session.List != nil, Load: a.Load, Resume: a.Session.Resume != nil, Close: a.Session.Close != nil, Pictures: a.Prompt.Image}
	// Grok wants to be told to use the sign-in it has. The other ways to sign in open a browser: never from here.
	c.SignedIn = len(v.Auth) == 0
	for _, m := range v.Auth {
		c.SignedIn = c.SignedIn || m.ID == "cached_token" || m.ID == "cursor_login" || m.ID == "opencode-login" // OpenCode needs none for a model with a key
	}
	for _, m := range v.Auth {
		if m.ID == "cached_token" {
			return c.call(ctx, "authenticate", obj{"methodId": m.ID, "_meta": obj{"headless": true}}, nil)
		}
	}
	return nil
}

// mind has the program ended when this one is, however that happens: Cursor's goes on for ever without its input.
func (c *Conn) mind() {
	if runtime.GOOS == "windows" {
		return
	}
	w := exec.Command("/bin/sh", "-c", `while kill -0 "$1" 2>/dev/null; do kill -0 "$2" 2>/dev/null || exit 0; sleep 3; done; kill "$2"`,
		"sh", strconv.Itoa(os.Getpid()), strconv.Itoa(c.cmd.Process.Pid))
	if w.Start() == nil {
		go w.Wait()
	}
}

// Gone is closed when the program has ended.
func (c *Conn) Gone() <-chan struct{} { return c.gone }

// Stop ends the program, and any turn under way with it. Cursor's doesn't end by itself when its input does.
func (c *Conn) Stop() {
	_ = c.in.Close()
	select {
	case <-c.gone:
		return
	case <-time.After(300 * time.Millisecond):
	}
	_ = c.cmd.Process.Kill()
	<-c.gone
}

type obj = map[string]any

func (c *Conn) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.writing.Lock()
	defer c.writing.Unlock()
	if _, err = c.in.Write(append(b, '\n')); err != nil {
		return c.ended()
	}
	return nil
}

func (c *Conn) ended() error {
	if s := c.errs.last(); s != "" {
		return fmt.Errorf("%w: %s", ErrGone, s)
	}
	return ErrGone
}

// ask sends a request and gives where its answer comes.
func (c *Conn) ask(method string, params any) (int, chan message, error) {
	w := make(chan message, 1)
	c.mu.Lock()
	c.n++
	id := c.n
	c.wait[id] = w
	c.mu.Unlock()
	if err := c.write(obj{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		c.forget(id)
		return 0, nil, err
	}
	return id, w, nil
}

func (c *Conn) forget(id int) {
	c.mu.Lock()
	delete(c.wait, id)
	c.mu.Unlock()
}

func (c *Conn) call(ctx context.Context, method string, params, into any) error {
	id, w, err := c.ask(method, params)
	if err != nil {
		return err
	}
	return c.answer(ctx, id, w, into)
}

func (c *Conn) answer(ctx context.Context, id int, w chan message, into any) error {
	defer c.forget(id)
	select {
	case m := <-w:
		return m.into(into)
	case <-c.gone:
		select {
		case m := <-w: // it answered, then ended
			return m.into(into)
		default:
			return c.ended()
		}
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m message) into(v any) error {
	if m.Error != nil {
		return m.Error
	}
	if v == nil || len(m.Result) == 0 {
		return nil
	}
	return json.Unmarshal(m.Result, v)
}

func (c *Conn) read(out io.Reader) {
	r := bufio.NewReaderSize(out, 64<<10)
	for {
		line, err := r.ReadBytes('\n') // a picture or a file's text can be long
		var m message
		if json.Unmarshal(line, &m) == nil {
			c.got(m)
		}
		if err != nil {
			return
		}
	}
}

func (c *Conn) got(m message) {
	asks := len(m.ID) > 0 && !bytes.Equal(m.ID, []byte("null"))
	switch {
	case m.Method == "":
		var id int
		if json.Unmarshal(m.ID, &id) != nil {
			return
		}
		c.mu.Lock()
		w := c.wait[id]
		delete(c.wait, id)
		c.mu.Unlock()
		if w != nil {
			w <- m
		}
	case m.Method == "session/update":
		if u, ok := readUpdate(m.Params); ok {
			c.tell(u)
		}
	case m.Method == "session/request_permission" && asks:
		go c.permission(m)
	case m.Method == "cursor/update_todos": // Cursor's own way to tell its plan, as a question
		if u, ok := cursorPlan(m.Params); ok {
			c.mu.Lock()
			if u.Session == "" && len(c.turns) == 1 { // it doesn't say whose
				for id := range c.turns {
					u.Session = id
				}
			}
			c.mu.Unlock()
			if u.Session != "" {
				c.tell(u)
			}
		}
		if asks {
			go c.write(obj{"jsonrpc": "2.0", "id": m.ID, "result": obj{}})
		}
	case asks:
		go c.write(obj{"jsonrpc": "2.0", "id": m.ID, "error": obj{"code": -32601, "message": "not offered"}})
	}
}

func (c *Conn) tell(u Update) {
	c.mu.Lock()
	u.Past = c.loading[u.Session]
	c.mu.Unlock()
	if c.o.Update != nil {
		c.o.Update(u)
	}
}

func (c *Conn) permission(m message) {
	var p struct {
		SessionID string `json:"sessionId"`
		ToolCall  rawTool
		Options   []Option
	}
	choice := ""
	if json.Unmarshal(m.Params, &p) == nil && c.o.Ask != nil {
		c.mu.Lock()
		ctx, t := c.over, c.turns[p.SessionID]
		if t != nil {
			ctx = t.ctx
		}
		c.mu.Unlock()
		choice = c.o.Ask(ctx, Ask{Session: p.SessionID, Tool: p.ToolCall.tool(), Options: p.Options})
		if ctx.Err() != nil || t != nil && t.off.Load() || !slices.ContainsFunc(p.Options, func(o Option) bool { return o.ID == choice }) {
			choice = "" // a yes that came after Cancel isn't one
		}
	}
	outcome := obj{"outcome": "cancelled"}
	if choice != "" {
		outcome = obj{"outcome": "selected", "optionId": choice}
	}
	_ = c.write(obj{"jsonrpc": "2.0", "id": m.ID, "result": obj{"outcome": outcome}})
}

// ---- conversations

// Session is a conversation the program knows. Cursor's lists only those started through this protocol: not those of
// its terminal, nor of the Cursor app.
type Session struct {
	ID      string    `json:"sessionId"`
	Dir     string    `json:"cwd"`
	Title   string    `json:"title"` // "": it has none yet
	Updated time.Time `json:"-"`
}

const mostPages = 100

// List gives the conversations of a folder, or with "" of all.
func (c *Conn) List(ctx context.Context, dir string) ([]Session, error) {
	if !c.Can.List {
		return nil, ErrCannot
	}
	var all []Session
	q := obj{}
	if dir != "" {
		q["cwd"] = dir
	}
	for range mostPages {
		var v struct {
			Sessions []struct {
				Session
				At string `json:"updatedAt"`
			} `json:"sessions"`
			Next string `json:"nextCursor"`
		}
		if err := c.call(ctx, "session/list", q, &v); err != nil {
			return nil, err
		}
		for _, s := range v.Sessions {
			s.Updated, _ = time.Parse(time.RFC3339, s.At)
			all = append(all, s.Session)
		}
		if v.Next == "" || v.Next == q["cursor"] {
			break
		}
		q["cursor"] = v.Next
	}
	return all, nil
}

// Settings are what can be chosen in a conversation, such as "mode" and "model".
type Settings []Setting

type Setting struct {
	ID, Name, Category, Value string
	Choices                   []Choice
}

type Choice struct{ Value, Name string }

// Get is the setting of that ID or category, or nil.
func (s Settings) Get(id string) *Setting {
	for _, by := range []func(Setting) string{func(x Setting) string { return x.ID }, func(x Setting) string { return x.Category }} {
		if i := slices.IndexFunc(s, func(x Setting) bool { return by(x) == id }); i >= 0 {
			return &s[i]
		}
	}
	return nil
}

func (s *Settings) UnmarshalJSON(b []byte) error {
	var raw []struct {
		ID, Name, Category string
		Current            any `json:"currentValue"`
		Options            []struct {
			Value, Name string
			Options     []Choice // a group of them
		}
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*s = nil
	for _, r := range raw {
		x := Setting{ID: r.ID, Name: r.Name, Category: r.Category}
		x.Value, _ = r.Current.(string)
		for _, o := range r.Options {
			if o.Options != nil {
				x.Choices = append(x.Choices, o.Options...)
			} else {
				x.Choices = append(x.Choices, Choice{o.Value, o.Name})
			}
		}
		*s = append(*s, x)
	}
	return nil
}

type opened struct {
	ID       string   `json:"sessionId"`
	Settings Settings `json:"configOptions"`
}

// New starts a conversation in a folder.
func (c *Conn) New(ctx context.Context, dir string) (string, Settings, error) {
	var v opened
	if err := c.call(ctx, "session/new", obj{"cwd": dir, "mcpServers": []any{}}, &v); err != nil {
		return "", nil, err
	}
	if v.ID == "" {
		return "", nil, errors.New("the program gave no conversation")
	}
	return v.ID, v.Settings, nil
}

// Load opens a conversation to go on with. What was said in it comes to Update first, with Past set.
func (c *Conn) Load(ctx context.Context, id, dir string) (Settings, error) {
	if !c.Can.Load {
		return nil, ErrCannot
	}
	c.mu.Lock()
	c.loading[id] = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.loading, id)
		c.mu.Unlock()
	}()
	return c.open(ctx, "session/load", id, dir)
}

// Resume opens one without reading back what was said.
func (c *Conn) Resume(ctx context.Context, id, dir string) (Settings, error) {
	if !c.Can.Resume {
		return nil, ErrCannot
	}
	return c.open(ctx, "session/resume", id, dir)
}

func (c *Conn) open(ctx context.Context, how, id, dir string) (Settings, error) {
	var v opened
	err := c.call(ctx, how, obj{"sessionId": id, "cwd": dir, "mcpServers": []any{}}, &v)
	return v.Settings, err
}

// Auto has an open conversation check each step by itself instead of asking for it, from its next step on. Only Grok's
// has that, and it can't be told to stop it: a conversation is asked about again once it was closed and opened anew.
func (c *Conn) Auto(ctx context.Context, id, dir string) error {
	if !c.Can.Resume {
		return ErrCannot
	}
	return c.call(ctx, "session/resume", obj{"sessionId": id, "cwd": dir, "mcpServers": []any{}, "_meta": obj{"autoMode": true}}, nil)
}

// Close lets go of a conversation, for another program to open. One that can't is ended with Stop instead.
func (c *Conn) Close(ctx context.Context, id string) error {
	if !c.Can.Close {
		return ErrCannot
	}
	return c.call(ctx, "session/close", obj{"sessionId": id}, nil)
}

// Set changes a setting and gives them all as they are then. Cursor's program keeps a model chosen so as the one for
// new conversations too.
func (c *Conn) Set(ctx context.Context, session, setting, value string) (Settings, error) {
	var v opened
	err := c.call(ctx, "session/set_config_option", obj{"sessionId": session, "configId": setting, "value": value}, &v)
	return v.Settings, err
}

type Picture struct {
	Type string // "image/png"
	Data []byte
}

const (
	Done      = "end_turn"
	Cancelled = "cancelled"
)

// Prompt sends a message and waits for the end of the turn: why it ended, Done or another. When ctx ends the turn is
// cancelled. A message sent during a turn ends that one with Cursor and waits for its end with Grok: Cancel first, or wait.
func (c *Conn) Prompt(ctx context.Context, session, text string, pictures ...Picture) (string, error) {
	parts := []any{obj{"type": "text", "text": text}}
	if len(pictures) > 0 && !c.Can.Pictures {
		return "", ErrCannot
	}
	for _, p := range pictures {
		parts = append(parts, obj{"type": "image", "mimeType": p.Type, "data": base64.StdEncoding.EncodeToString(p.Data)})
	}
	t := &turn{}
	t.ctx, t.stop = context.WithCancel(c.over)
	c.mu.Lock()
	if before := c.turns[session]; before != nil {
		before.off.Store(true)
		defer before.stop()
	}
	c.turns[session] = t
	c.mu.Unlock()
	defer func() {
		t.stop()
		c.mu.Lock()
		if c.turns[session] == t {
			delete(c.turns, session)
		}
		c.mu.Unlock()
	}()
	id, w, err := c.ask("session/prompt", obj{"sessionId": session, "prompt": parts})
	if err != nil {
		return "", err
	}
	// Only now: told to cancel before it has the message, the program would go on with it.
	quit := context.AfterFunc(ctx, func() {
		c.mu.Lock()
		now := c.turns[session] == t // not the one after it
		c.mu.Unlock()
		if now {
			_ = c.Cancel(session)
		}
	})
	defer quit()
	// The answer to a cancelled one is waited for, but not for ever.
	patient, stop := context.WithCancel(context.Background())
	defer stop()
	defer context.AfterFunc(ctx, func() { time.AfterFunc(c.patience, stop) })()
	var v struct {
		Why string `json:"stopReason"`
	}
	err = c.answer(patient, id, w, &v)
	if ctx.Err() != nil && (err != nil || v.Why == Cancelled) {
		return Cancelled, ctx.Err()
	}
	return v.Why, err
}

// Cancel stops the turn under way; its Prompt returns Cancelled. Questions still open are refused.
func (c *Conn) Cancel(session string) error {
	c.mu.Lock()
	t := c.turns[session]
	c.mu.Unlock()
	if t != nil { // the program hears of it before its open question is refused, which would end the turn in another way
		t.off.Store(true)
		defer t.stop()
	}
	return c.write(obj{"jsonrpc": "2.0", "method": "session/cancel", "params": obj{"sessionId": session}})
}

// tail keeps the end of what the program writes about its troubles.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if n := len(t.b) - 2000; n > 0 {
		t.b = append([]byte(nil), t.b[n:]...)
	}
	return len(p), nil
}

func (t *tail) last() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	l := strings.Split(strings.TrimSpace(string(t.b)), "\n")
	return strings.TrimSpace(l[len(l)-1])
}
