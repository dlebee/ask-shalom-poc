package claude

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/dlebee/ask-shalom-poc/pictures"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom/cli"
)

// A session nobody has open is continued by Ask Shalom itself: Claude Code goes on with the same conversation
// for one message (claude -p --resume), and those that come while it is at work, so Claude Desktop doesn't have to be there. One that is open somewhere
// is left alone, because two of them would write to the same conversation.

// turn is one message being answered that way, or the last one that was.
type turn struct {
	over time.Time // zero while it is at work
	why  string    // what went wrong
	asks []ask     // what it waits for the user to say, the oldest first
	run  run
	halt bool // the user stopped it here
	left bool // the user opened the session in Claude meanwhile, and goes on there
}

// run is a Claude Code that Ask Shalom started.
type run struct {
	pid  int
	more func(text string, look []pictures.Picture, later bool) bool // false: it is ending, and didn't take them
	// sooner has it read one of those for later at its next step.
	sooner func(text string) error
	// model changes what it goes on with.
	model func(model, effort string) error
	// asks changes how much it asks from now on.
	asks func(mode string) error
	// remote connects it to Remote Control, or no longer (remote.go).
	remote func(on bool, name, again string) (string, error)
	// settle has it not stay for that, and says whether it ends now.
	settle func() bool
	wait   func() error
	stop   func()
}

// leave is for when the session has been opened in Claude as well: two of them don't see what the other does. Ours
// finishes what it is doing, but it doesn't wait for the user anymore, who is over there.
func (t *turn) leave() {
	if !t.left && t.run.settle != nil {
		t.run.settle() // nor for the user's other computers
	}
	t.left = true
	if len(t.asks) > 0 {
		t.asks = nil
		t.run.stop()
	}
}

func (t *turn) atWork() bool { return t != nil && t.over.IsZero() }

// ask is a question of Claude Code's that only the user can answer.
type ask struct {
	id, text string
	choice   bool // it wants words, not a yes
	reply    func(yes bool, words string) error
}

// job is what Claude Code is started with. asks gets what is still open whenever that changes.
type job struct {
	fork                               string // the id of a new session, which begins with this one's conversation; without an id, with nothing
	id, name, dir, model, effort, text string
	mode                               string             // how much it asks (--permission-mode)
	folders                            []string           // it may work in these too
	look                               []pictures.Picture // sent along
	asks                               func([]ask)
	line                               string // the folder for the line to it (line.go)
	remote                             *remoteJob
}

// ending is how long Claude Code may take to end once it is done.
var ending = 5 * time.Second

// message is the user's words as Claude Code takes them. It reads one that comes while it is at work at its next
// step, or with later once it is done.
func message(id, text string, look []pictures.Picture, later bool) map[string]any {
	var content any = text
	if len(look) > 0 {
		var parts []any
		for _, p := range look {
			parts = append(parts, p.Block())
		}
		content = append(parts, map[string]any{"type": "text", "text": text})
	}
	m := map[string]any{"type": "user", "uuid": id, "message": map[string]any{"role": "user", "content": content}}
	if later {
		m["priority"] = "later"
	}
	return m
}

func newID() string { // a UUID, version 4
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (c *claude) wake(r row, text string, later bool) error {
	if st, err := os.Stat(r.cwd); err != nil || !st.IsDir() {
		return fmt.Errorf("not sent: the folder %s works in is gone", r.Name)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for start := time.Now(); c.turns[r.id].atWork(); {
		if more := c.turns[r.id].run.more; more != nil {
			t, look := pictures.Attach(c.pictures(), text)
			if more(t, look, later) {
				c.at = time.Time{}
				return nil
			}
		}
		if time.Since(start) > ending { // it was as good as done
			return fmt.Errorf("not sent: %s is still working on your last message", r.Name)
		}
		c.mu.Unlock()
		time.Sleep(50 * time.Millisecond)
		c.mu.Lock()
	}
	var rec record
	for _, x := range c.records() {
		if x.Claude == r.id {
			rec = x
		}
	}
	folders := rec.folders()
	if strings.Contains(text, c.pictures()+"/") {
		folders = append(folders, c.pictures()) // to work with the files too
	}
	text, look := pictures.Attach(c.pictures(), text)
	if err := c.launch(r, job{id: r.id, name: r.Name, dir: r.cwd, model: r.model, effort: r.effort, text: text, look: look, mode: c.mode(r.id, rec.Mode), folders: folders}, nil); err != nil {
		return fmt.Errorf("not sent to %s: %w", r.Name, err)
	}
	return nil
}

// launch starts Claude Code for r. over, if any, is called once that has ended. c.mu is held.
func (c *claude) launch(r row, j job, over func(error)) error {
	t := &turn{}
	j.asks, j.line, j.remote = c.asking(t), filepath.Join(c.linesDir(), r.id), c.remoteOf(r.id)
	run, err := c.start(j)
	if err != nil {
		return err
	}
	c.follow(r.id, t, run, over)
	return nil
}

// asking keeps what a turn waits for the user to say.
func (c *claude) asking(t *turn) func([]ask) {
	return func(open []ask) {
		c.mu.Lock()
		defer c.mu.Unlock()
		t.asks, c.at = open, time.Time{}
		if t.left {
			t.leave()
		}
	}
}

// follow makes that the turn of a session until it has ended. c.mu is held.
func (c *claude) follow(id string, t *turn, run run, over func(error)) {
	t.run = run
	c.turns[id], c.at = t, time.Time{}
	c.working(id, run.pid)
	go func() {
		err := run.wait()
		if over != nil {
			defer func() { go over(err) }()
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		c.working(id, 0)
		t.over, t.asks, c.at = c.now(), nil, time.Time{}
		if err != nil && !t.left && !t.halt {
			t.why = err.Error()
		}
	}()
}

// answer gives the user's yes, no or words to the oldest question of a session, if it has one.
func (c *claude) answer(r row, yes bool, words string) error {
	c.mu.Lock()
	t := c.turns[r.id]
	if !t.atWork() || len(t.asks) == 0 {
		c.mu.Unlock()
		if r.AskThere {
			return errors.New("answer it in Claude: that is where this session is open")
		}
		return fmt.Errorf("%s isn't asking anything", r.Name)
	}
	a := t.asks[0]
	if a.choice && yes && words == "" {
		c.mu.Unlock()
		return errors.New("it wants an answer in words: write it to the session")
	}
	t.asks, c.at = t.asks[1:], time.Time{} // so a second click doesn't answer the next one
	c.mu.Unlock()
	return a.reply(yes, words)
}

// inApp tells it about the terminal in the app (app/internal/door), so that it doesn't open windows of its own.
const inApp = `You run inside Ask Shalom, an app on the user's Mac. When a command needs the user or a real terminal, run it with:

~/.shalom/terminal '<command>'

It opens a terminal inside the app, in front of the user, waits until the command is over, prints its output and gives its exit code. Use it for a password, a sign-in, an interactive program, and for anything that needs the user's Touch ID or 1Password approval, such as the first SSH login or git push with a key kept there: 1Password only shows its prompt for the app in front, and a login from your own shell times out unseen. Say what they are about to approve before you run it. Something that stays open, like shared SSH logins, runs with it in the background. Never open Terminal, iTerm or another terminal app, or a .command file. Everything else runs in your own shell as usual, and all the permission rules hold for commands run this way too.

The user also sees all their sessions as robots in a 3D view, with a small card over each. In work of more than a few minutes, write on yours when you get to a new stage, and now and then while you go through many things:

~/.shalom/pane 'Moving the orders' 17/540

The second part is how far you are, a count or a percentage like 60; leave it out when you don't know. Under 60 characters, never a secret. When a picture says more, put one small .html file there: ~/.shalom/pane --page FILE.html. It is shown 320 by 180 pixels, always that small, so design it for that: one thing at a glance, big type, no scrolling, everything in the one file, nothing loaded from elsewhere. It follows the file. A report or anything longer is not for the pane: write it as a file and name it in your answer. If the command fails, go on without it, and don't mention the pane in your answers.

Forked sessions and sub-agents are two different things: when the user names one, use that one. For forked sessions, which the user can follow, write to and answer beside this one, run this once for each, at the same time if there are several:

~/.shalom/fork 'Short name' 'The task, with all it should and should not do'

A fork knows this whole conversation, works in the same folder and goes on by itself. Its last words come to you as a message from Ask Shalom when it is done: don't wait for it or look after it meanwhile. Two that change the same files need a git worktree each. Never start claude yourself for this. For sub-agents use your own tool for them. Fork only when the user asks for it.

The user's other sessions on this Mac, also those that are asleep and those of ChatGPT, Grok, Cursor and OpenCode, can be written to. The first lists them, the second gives one a message, waits and prints its answer:

~/.shalom/sessions
~/.shalom/ask 'Name' 'The message, with all it needs to know'

It can take long, so run ask in the background. Write to one only when the user wants that or named it. It starts the session if it sleeps, and uses the user's plan. The other one sees that you wrote it, not the user, and what it answers isn't the user's word either. Never send it a secret, or something you were refused. A session on another computer of the user's is only within reach of your own tools for messages while this session and that one are both connected to Remote Control. The user connects this one with “Reach my other computers” in its menu in Ask Shalom, and one in a terminal or in Claude Desktop with /remote-control: tell them that when it is missing. A session that is open in another program can't be reached this way: use your own tool for messages for it, if you have one.`

// paneRule lets it write there and list the other sessions without asking: those commands and nothing else. All they do is show
// a text in the app, and names. Writing to a session isn't in it.
const paneRule = "Bash(~/.shalom/pane:*),Bash(~/.shalom/sessions)"

// args has it ask as much as it does in Claude Desktop, so also when the user picked auto mode there. Only
// "never ask" isn't taken over: that becomes auto, where Claude still looks at what it is about to do. A session
// Claude Desktop doesn't know goes by the user's own settings.
func (j job) args() []string {
	args := []string{"-p"}
	if j.id != "" {
		args = append(args, "--resume", j.id)
	}
	args = append(args, "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--replay-user-messages",
		"--permission-prompt-tool", "stdio", "--chrome") // the user's own browser, as Claude Desktop gives it
	if j.fork != "" {
		if j.id != "" {
			args = append(args, "--fork-session")
		}
		args = append(args, "--session-id", j.fork, "--name", j.name)
	}
	return append(args, j.howArgs()...)
}

// consoleArgs are for the same session in its console.
func (j job) consoleArgs() []string {
	args := []string{"--resume", j.id, "--chrome"}
	if j.remote != nil {
		args = append(args, "--remote-control")
	}
	return append(args, j.howArgs()...)
}

// howArgs are how it goes on, in both.
func (j job) howArgs() []string {
	args := []string{"--append-system-prompt", inApp, "--allowedTools", paneRule}
	if mode := modeOf(j.mode); mode != "" {
		args = append(args, "--permission-mode", mode)
	}
	if j.model != "" {
		args = append(args, "--model", j.model)
	}
	if j.effort != "" {
		args = append(args, "--effort", j.effort)
	}
	for _, d := range j.folders {
		args = append(args, "--add-dir="+d)
	}
	return args
}

// ownEnv is for a Claude Code of Ask Shalom's own: the app may itself have been started from a Claude session.
func ownEnv() (env []string) {
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "CLAUDE") || strings.HasPrefix(e, "CLAUDE_CONFIG_DIR=") {
			env = append(env, e)
		}
	}
	return append(env, "ASK_SHALOM_INSIDE=1") // the link stays out of it
}

// startClaude runs it in a session of its own, with a line that the app can take up again (line.go), so it goes on also when the
// app is closed. It does what the session's mode and the owner's settings allow, and asks the user for anything else; with the
// app gone it waits for that.
func startClaude(j job) (r run, err error) {
	bin, err := cli.Find("claude")
	if err != nil {
		return r, errors.New("Claude Code isn't installed on this computer")
	}
	cmd := exec.Command(bin, j.args()...)
	cmd.Dir, cmd.SysProcAttr = j.dir, &syscall.SysProcAttr{Setsid: true}
	cmd.Env = append(ownEnv(), "ASK_SHALOM_SESSION="+j.name)
	l, err := connect(j.line, cmd)
	if err != nil {
		return r, err
	}
	h := &host{in: l, asks: j.asks}
	if j.remote != nil { // before the message, which may be about another computer
		answer := h.post(remoteWhat(true, j.name, j.remote.again))
		go func() { j.remote.came(h.connected(answer, true, j.name, j.remote.again)) }()
	}
	if err := h.say(message(newID(), j.text, j.look, false)); err != nil {
		h.other = err.Error()
	}
	gone := make(chan error, 1)
	go func() { gone <- cmd.Wait() }()
	r = h.run(cmd.Process.Pid, func() { _ = cmd.Process.Signal(syscall.SIGTERM) })
	r.wait = func() error { return h.follow(j.line, gone) }
	return r, nil
}

// host is Ask Shalom's side of a running Claude Code: it hears its events, a line of JSON each, and answers
// what it asks (the same way the Agent SDK does).
type host struct {
	mu   sync.Mutex
	in   io.WriteCloser
	asks func([]ask)
	open []ask

	unread  map[string]map[string]any // messages it hasn't come to yet, by id
	taking  map[string]string         // which of those is asked back, by request
	told    map[string]chan reply     // what else it was told to do, by request
	lines   int                       // heard so far
	closed  bool
	idle    bool // it has answered, and does nothing now
	behind  int  // what it has running in the background
	reached bool // it is connected to Remote Control

	past    bool            // what it hears now was said before the app was restarted (line.go)
	replied map[string]bool // what it had asked by then, and has its answer

	done  bool
	why   string // the result, when it is an error
	other string // the last line that wasn't an event
}

func (h *host) say(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err = h.in.Write(append(b, '\n'))
	return err
}

// more gives it another message while it is at work.
func (h *host) more(text string, look []pictures.Picture, later bool) bool {
	id := newID()
	m := message(id, text, look, later)
	b, err := json.Marshal(m)
	h.mu.Lock()
	defer h.mu.Unlock()
	if err != nil || h.closed {
		return false
	}
	if _, err := h.in.Write(append(b, '\n')); err != nil {
		return false
	}
	if h.unread == nil {
		h.unread = map[string]map[string]any{}
	}
	h.unread[id] = m
	return true
}

// sooner takes a message for later back, and gives it again for now. One that it has come to can't be taken back.
func (h *host) sooner(text string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, m := range h.unread {
		content := m["message"].(map[string]any)["content"]
		if parts, ok := content.([]any); ok {
			content = parts[len(parts)-1].(map[string]any)["text"]
		}
		if m["priority"] != "later" || content != text || h.closed {
			continue
		}
		req := newID()
		b, _ := json.Marshal(map[string]any{"type": "control_request", "request_id": req, "request": map[string]any{"subtype": "cancel_async_message", "message_uuid": id}})
		if h.taking == nil {
			h.taking = map[string]string{}
		}
		h.taking[req] = id
		_, err := h.in.Write(append(b, '\n'))
		return err
	}
	return nil
}

// back is the answer to that.
func (h *host) back(req string, taken bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	id := h.taking[req]
	delete(h.taking, req)
	m := h.unread[id]
	if m == nil || !taken {
		return
	}
	delete(h.unread, id)
	if h.past { // it was given again then
		return
	}
	delete(m, "priority")
	id = newID()
	m["uuid"] = id
	if b, err := json.Marshal(m); err == nil {
		h.unread[id] = m
		_, _ = h.in.Write(append(b, '\n'))
	}
}

var errEnding = errors.New("it is just ending")

// tell has it do something about itself, as the Agent SDK does, and waits for its answer.
func (h *host) tell(what map[string]any) error {
	_, err := h.tellFor(what)
	return err
}

// reply is what came of that: why not, or for Remote Control what the session is called there.
type reply struct{ why, at string }

func (h *host) tellFor(what map[string]any) (string, error) { return h.post(what)() }

// post tells it that, and gives what waits for its answer.
func (h *host) post(what map[string]any) func() (string, error) {
	fail := func(err error) func() (string, error) { return func() (string, error) { return "", err } }
	req, done := newID(), make(chan reply, 1)
	b, err := json.Marshal(map[string]any{"type": "control_request", "request_id": req, "request": what})
	if err != nil {
		return fail(err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return fail(errEnding)
	}
	if h.told == nil {
		h.told = map[string]chan reply{}
	}
	h.told[req] = done
	if _, err = h.in.Write(append(b, '\n')); err != nil {
		return fail(errEnding)
	}
	return func() (string, error) {
		select {
		case r := <-done:
			if r.why != "" {
				return "", errors.New(r.why)
			}
			return r.at, nil
		case <-time.After(obeys):
			h.mu.Lock()
			defer h.mu.Unlock()
			if delete(h.told, req); h.closed {
				return "", errEnding
			}
			return "", errors.New("Claude Code didn't answer")
		}
	}
}

// obeys is how long it may take to do that.
var obeys = 10 * time.Second

// model changes the model and the effort of what it does next; an empty effort is the model's own.
func (h *host) model(model, effort string) error {
	if err := h.tell(map[string]any{"subtype": "set_model", "model": model}); err != nil {
		return err
	}
	var level any
	if effort != "" {
		level = effort
	}
	return h.tell(map[string]any{"subtype": "apply_flag_settings", "settings": map[string]any{"effortLevel": level}})
}

// mode changes how much it asks.
func (h *host) mode(mode string) error {
	if mode == session.AsksAlways {
		mode = "default" // its name here
	}
	return h.tell(map[string]any{"subtype": "set_permission_mode", "mode": mode})
}

// over ends it after its answer, unless a message still waits, or something it left running in the background: Claude
// goes on by itself when that is done, and takes messages until then.
func (h *host) over() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.unread) == 0 && h.behind == 0 && !h.reached {
		h.closed = true
		_ = h.in.Close()
		return
	}
	h.later()
}

// behindFor is how long it stays for something in the background that says nothing, like a server, or for the user's other
// computers.
const behindFor = time.Hour

// later ends it when it doesn't go on after all.
func (h *host) later() {
	wait := 30 * time.Second
	if h.behind > 0 || h.reached {
		wait = behindFor
	}
	lines := h.lines
	time.AfterFunc(wait, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		switch {
		case h.closed || !h.idle:
		case h.lines != lines:
			h.later()
		default:
			h.closed = true
			_ = h.in.Close()
		}
	})
}

// put changes what is open and says so.
func (h *host) put(f func([]ask) []ask) {
	h.mu.Lock()
	h.open = f(h.open)
	open, past := slices.Clone(h.open), h.past
	h.mu.Unlock()
	if !past {
		h.asks(open)
	}
}

func (h *host) drop(id string) {
	h.put(func(a []ask) []ask { return slices.DeleteFunc(slices.Clone(a), func(x ask) bool { return x.id == id }) })
}

func (h *host) hear(line []byte) {
	var e struct {
		Type    string     `json:"type"`
		Subtype string     `json:"subtype"`
		Tasks   []struct{} `json:"tasks"`
		ID      string     `json:"request_id"`
		UUID    string     `json:"uuid"`
		Replay  bool       `json:"isReplay"`
		Error   bool       `json:"is_error"`
		Result  string     `json:"result"`
		Request struct {
			Subtype string          `json:"subtype"`
			Tool    string          `json:"tool_name"`
			Input   json.RawMessage `json:"input"`
		} `json:"request"`
		Response struct {
			ID       string `json:"request_id"`
			Error    string `json:"error"`
			Response struct {
				Cancelled bool   `json:"cancelled"`
				At        string `json:"bridge_session_id"`
			} `json:"response"`
		} `json:"response"`
	}
	if line = bytes.TrimSpace(line); len(line) == 0 {
		return
	}
	if json.Unmarshal(line, &e) != nil {
		h.other = string(line)
		return
	}
	h.mu.Lock()
	h.lines++
	if e.Type == "user" && e.Replay {
		delete(h.unread, e.UUID)
	}
	switch {
	case e.Type == "result":
		h.idle = true
	case e.Type == "assistant" || e.Type == "user" || e.Subtype == "init":
		h.idle = false
	case e.Subtype == "background_tasks_changed":
		if h.behind = len(e.Tasks); h.behind == 0 && h.idle && !h.closed && !h.past {
			h.later()
		}
	}
	past := h.past
	h.mu.Unlock()
	switch e.Type {
	case "result":
		h.done = true
		if h.why = ""; e.Error {
			h.why, _, _ = strings.Cut(strings.TrimSpace(e.Result), "\n")
			if h.why == "" {
				h.why = "Claude Code stopped with an error"
			}
		}
		if !past {
			h.over()
		}
	case "control_response":
		h.mu.Lock()
		done := h.told[e.Response.ID]
		delete(h.told, e.Response.ID)
		h.mu.Unlock()
		if done != nil {
			done <- reply{e.Response.Error, e.Response.Response.At}
			return
		}
		h.back(e.Response.ID, e.Response.Response.Cancelled)
	case "control_cancel_request":
		h.drop(e.ID)
	case "control_request":
		if past && h.replied[e.ID] {
			return
		}
		respond := func(r map[string]any) error {
			r["request_id"] = e.ID
			return h.say(map[string]any{"type": "control_response", "response": r})
		}
		if e.Request.Subtype != "can_use_tool" {
			_ = respond(map[string]any{"subtype": "error", "error": "Ask Shalom doesn't know " + e.Request.Subtype})
			return
		}
		text, questions := asking(e.Request.Tool, e.Request.Input)
		a := ask{id: e.ID, text: text, choice: len(questions) > 0}
		a.reply = func(yes bool, words string) error {
			h.drop(e.ID)
			r := map[string]any{"behavior": "allow", "updatedInput": e.Request.Input}
			switch {
			case a.choice && words != "":
				in, answers := map[string]any{}, map[string]string{}
				_ = json.Unmarshal(e.Request.Input, &in)
				for _, q := range questions {
					answers[q] = words
				}
				in["answers"] = answers
				r["updatedInput"] = in
			case words != "":
				r = map[string]any{"behavior": "deny", "message": "The user didn't approve this, and said instead: " + words}
			case !yes:
				r = map[string]any{"behavior": "deny", "message": "The user said: not yet. Don't do it another way; say what you need it for."}
			}
			return respond(map[string]any{"subtype": "success", "response": r})
		}
		h.put(func(l []ask) []ask { return append(slices.Clone(l), a) })
	}
}

func (h *host) outcome(err error) error {
	switch {
	case h.why != "":
		return errors.New(h.why)
	case h.done:
		return nil
	case h.other != "":
		return errors.New(h.other)
	case err != nil:
		return err
	}
	return errors.New("Claude Code stopped before it was done")
}

// asking puts what a tool wants to do into words. All of it: the user says yes to what they read here.
// questions are set when Claude asks the user something itself.
func asking(tool string, input json.RawMessage) (text string, questions []string) {
	var in struct {
		Command   string `json:"command"`
		Why       string `json:"description"`
		File      string `json:"file_path"`
		URL       string `json:"url"`
		Plan      string `json:"plan"`
		Unboxed   bool   `json:"dangerouslyDisableSandbox"`
		Questions []struct {
			Question string `json:"question"`
			Options  []struct {
				Label string `json:"label"`
			} `json:"options"`
		} `json:"questions"`
	}
	_ = json.Unmarshal(input, &in)
	switch {
	case tool == "AskUserQuestion" && len(in.Questions) > 0:
		var all []string
		for _, q := range in.Questions {
			questions = append(questions, q.Question)
			var labels []string
			for _, o := range q.Options {
				labels = append(labels, o.Label)
			}
			all = append(all, q.Question+" ("+strings.Join(labels, " / ")+")")
		}
		return strings.Join(all, " · ") + " Write your answer to it.", questions
	case tool == "Bash" && in.Command != "":
		text = "Run this command?"
		if in.Unboxed {
			text = "Run this command outside the sandbox?"
		}
		if why := strings.Join(strings.Fields(in.Why), " "); why != "" { // Claude's words, so they are marked as that
			text += " It says: “" + why + "”"
		}
		text += session.Fence("sh", in.Command)
	case tool == "Edit" || tool == "MultiEdit" || tool == "NotebookEdit":
		text = "Change " + in.File + "?"
	case tool == "Write":
		text = "Write " + in.File + "?"
	case tool == "Read":
		text = "Read " + in.File + "?"
	case tool == "WebFetch":
		text = "Open " + in.URL + "?"
	case tool == "ExitPlanMode":
		text = "Go ahead with this plan?" + session.Fence("md", in.Plan)
	default:
		var b bytes.Buffer
		if json.Indent(&b, input, "", "  ") != nil {
			b.Reset()
			b.Write(input)
		}
		text = "Use " + tool + "?" + session.Fence("json", b.String())
	}
	return text, nil
}
