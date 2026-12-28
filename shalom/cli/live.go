package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

// live is the Cursor CLI kept open (`cursor-agent acp`, the Agent Client Protocol: JSON-RPC on stdio).
// Started anew for every step it takes two seconds before it even asks its model.
type live struct {
	bin, model, dir string

	mu   sync.Mutex // one step at a time
	c    *conn
	id   string // the conversation under way
	seen string // what it has read and said, rendered
	next chan string
}

// canLive: this mode offers a model at its standard effort only, so another effort can't use it.
func (m *Model) canLive() bool {
	return m.Kind == Cursor && (m.Model == "" || effortSuffix.FindString(strings.TrimSuffix(m.Model, "-fast")) == "")
}

var effortSuffix = regexp.MustCompile(`-(none|minimal|low|medium|high|xhigh|extra-high|max)$`)

type conn struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	gone chan struct{} // closed when the program has ended

	mu   sync.Mutex
	n    int
	wait map[int]chan rpc
	text map[string]*strings.Builder // of each conversation's answer under way
}

type rpc struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (l *live) open(ctx context.Context) (*conn, error) {
	args := []string{"--trust"}
	if l.model != "" {
		args = append(args, "--model", l.model)
	}
	cmd := exec.Command(l.bin, append(args, "acp")...)
	cmd.Dir, cmd.WaitDelay = l.dir, time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &conn{cmd: cmd, in: in, gone: make(chan struct{}), wait: map[int]chan rpc{}, text: map[string]*strings.Builder{}}
	go func() {
		c.read(out)
		close(c.gone)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	if _, err := c.call(ctx, "initialize", map[string]any{"protocolVersion": 1, "clientInfo": map[string]any{"name": "ask-shalom", "version": "1"},
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": false, "writeTextFile": false}, "terminal": false}}); err != nil {
		c.close()
		return nil, err
	}
	return c, nil
}

func (c *conn) close() {
	_ = c.in.Close()
	_ = c.cmd.Process.Kill()
}

func (c *conn) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = c.in.Write(append(b, '\n'))
	return err
}

func (c *conn) read(out io.Reader) {
	s := bufio.NewScanner(out)
	s.Buffer(nil, 16<<20)
	for s.Scan() {
		var m rpc
		if json.Unmarshal(s.Bytes(), &m) != nil {
			continue
		}
		switch {
		case m.Method == "session/update":
			var p struct {
				SessionID string `json:"sessionId"`
				Update    struct {
					Kind    string `json:"sessionUpdate"`
					Content json.RawMessage
				} `json:"update"`
			}
			var part struct{ Text string }
			if json.Unmarshal(m.Params, &p) != nil || p.Update.Kind != "agent_message_chunk" || json.Unmarshal(p.Update.Content, &part) != nil {
				continue
			}
			c.mu.Lock()
			if b := c.text[p.SessionID]; b != nil {
				b.WriteString(part.Text)
			}
			c.mu.Unlock()
		case m.Method != "" && len(m.ID) > 0: // it asks for something, such as leave to use a tool: no
			if m.Method == "session/request_permission" {
				go c.write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}})
			} else {
				go c.write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "not offered"}})
			}
		case m.Method == "":
			var id int
			if json.Unmarshal(m.ID, &id) != nil {
				continue
			}
			c.mu.Lock()
			w := c.wait[id]
			delete(c.wait, id)
			c.mu.Unlock()
			if w != nil {
				w <- m
			}
		}
	}
}

func (c *conn) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	w := make(chan rpc, 1)
	c.mu.Lock()
	c.n++
	id := c.n
	c.wait[id] = w
	c.mu.Unlock()
	if err := c.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return nil, err
	}
	select {
	case m := <-w:
		if m.Error != nil {
			return nil, fmt.Errorf("%s: %s", method, m.Error.Message)
		}
		return m.Result, nil
	case <-c.gone:
		return nil, errors.New("the Cursor CLI stopped")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// fresh starts an empty conversation in ask mode, where it can change nothing.
func (c *conn) fresh(ctx context.Context, dir string) (string, error) {
	r, err := c.call(ctx, "session/new", map[string]any{"cwd": dir, "mcpServers": []any{}})
	if err != nil {
		return "", err
	}
	var v struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(r, &v); err != nil || v.SessionID == "" {
		return "", errors.New("the Cursor CLI gave no session")
	}
	_, err = c.call(ctx, "session/set_mode", map[string]any{"sessionId": v.SessionID, "modeId": "ask"})
	return v.SessionID, err
}

// errNotOpen: nothing was asked, so the caller can ask in another way at once.
var errNotOpen = errors.New("not open")

// ready has the program running and an empty conversation waiting. Call with l.mu held.
func (l *live) ready(ctx context.Context) error {
	if l.c != nil {
		select {
		case <-l.c.gone:
			l.drop()
		default:
			return nil
		}
	}
	c, err := l.open(ctx)
	if err != nil {
		return err
	}
	l.c = c
	l.ahead()
	return nil
}

// ahead makes the next conversation while there is time.
func (l *live) ahead() {
	next, c := make(chan string, 1), l.c
	l.next = next
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), giveUp)
		defer cancel()
		id, _ := c.fresh(ctx, l.dir)
		next <- id
	}()
}

func (l *live) drop() {
	if l.c != nil {
		l.c.close()
	}
	l.c, l.id, l.seen, l.next = nil, "", "", nil
}

func (l *live) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.drop()
}

func (l *live) warm() {
	l.mu.Lock()
	defer l.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), giveUp)
	defer cancel()
	_ = l.ready(ctx)
}

// ask sends the whole conversation, or only what is new when it goes on from the last step.
func (l *live) ask(ctx context.Context, system, prompt string) (shalom.Message, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.ready(ctx); err != nil {
		l.drop()
		return shalom.Message{}, errors.Join(errNotOpen, err)
	}
	all := system + "\n\n" + strings.TrimSuffix(prompt, "YOU:")
	say, goesOn := strings.CutPrefix(all, l.seen)
	if goesOn = goesOn && l.seen != "" && l.id != ""; !goesOn {
		select {
		case l.id = <-l.next:
		case <-ctx.Done():
			l.drop()
			return shalom.Message{}, ctx.Err()
		}
		l.ahead()
		if l.id == "" {
			l.drop()
			return shalom.Message{}, errNotOpen
		}
		say = all
	}
	c, id := l.c, l.id
	var text strings.Builder
	c.mu.Lock()
	c.text[id] = &text
	c.mu.Unlock()
	r, err := c.call(ctx, "session/prompt", map[string]any{"sessionId": id, "prompt": []any{map[string]any{"type": "text", "text": say + "YOU:"}}})
	c.mu.Lock()
	delete(c.text, id)
	answer := text.String()
	c.mu.Unlock()
	if err != nil { // too slow, or stopped: the next step starts clean
		l.drop()
		return shalom.Message{}, err
	}
	var v struct {
		StopReason string `json:"stopReason"`
	}
	_ = json.Unmarshal(r, &v)
	a, err := Parse(answer)
	if err != nil {
		l.id, l.seen = "", ""
		return a, fmt.Errorf("%w (%s)", err, v.StopReason)
	}
	if len(a.ToolCalls) > 0 { // as render writes it in the next step
		_, conv := render([]shalom.Message{a}, nil)
		l.seen = all + strings.TrimSuffix(conv, "YOU:")
	} else {
		l.id, l.seen = "", "" // the turn is over; the next one starts from the memory
	}
	a.Tokens = (len(all) + len(answer)) / 4 // it doesn't say; about right for English
	return a, nil
}
