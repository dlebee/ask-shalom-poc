// Package appserver speaks with codex app-server, Codex's own interface for apps like this one, with the owner's own
// ChatGPT sign-in. Parts of it are marked experimental (codex-cli 0.180.0).
package appserver

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom/cli"
)

// Gone is the Method of the last event: the server has stopped.
const Gone = "gone"

// Event is something it says by itself. With an ID it asks, and waits for Reply or Refuse.
type Event struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
}

// Client is one server, a process of ours. It ends with the app.
type Client struct {
	cmd *exec.Cmd
	in  io.WriteCloser

	mu   sync.Mutex
	last int
	wait map[int]chan line
	over bool
}

type line struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
	Result json.RawMessage
	Error  *struct{ Message string }
}

// ErrStopped: the server isn't there any more.
var ErrStopped = errors.New("Codex stopped")

// Start runs one in dir. said gets the events, in order; it mustn't Ask in there, only from elsewhere.
func Start(ctx context.Context, dir string, said func(Event)) (*Client, error) {
	bin, err := cli.Find("codex")
	if err != nil {
		return nil, errors.New("Codex isn't installed on this Mac")
	}
	c := &Client{wait: map[int]chan line{}, cmd: exec.Command(bin, "app-server")}
	c.cmd.Dir, c.cmd.WaitDelay = dir, time.Second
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
	go c.read(out, said)
	if err := c.Ask(ctx, "initialize", map[string]any{
		"clientInfo":   map[string]any{"name": "ask-shalom", "title": "Ask Shalom", "version": "0.1"},
		"capabilities": map[string]any{"experimentalApi": true},
	}, nil); err != nil {
		c.Close()
		return nil, err
	}
	return c, c.send(map[string]any{"method": "initialized"})
}

func (c *Client) read(out io.Reader, said func(Event)) {
	s := bufio.NewScanner(out)
	s.Buffer(nil, 64<<20)
	for s.Scan() {
		var l line
		if json.Unmarshal(s.Bytes(), &l) != nil {
			continue
		}
		if l.Method != "" {
			said(Event{l.ID, l.Method, l.Params})
			continue
		}
		var id int
		if json.Unmarshal(l.ID, &id) != nil {
			continue
		}
		c.mu.Lock()
		ch := c.wait[id]
		delete(c.wait, id)
		c.mu.Unlock()
		if ch != nil {
			ch <- l
		}
	}
	c.mu.Lock()
	c.over = true
	for id, ch := range c.wait {
		delete(c.wait, id)
		close(ch)
	}
	c.mu.Unlock()
	_ = c.cmd.Process.Kill() // it may only have closed its output, or said a line too long to read
	said(Event{Method: Gone})
	_ = c.cmd.Wait()
}

func (c *Client) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, err := c.in.Write(append(b, '\n')); err != nil {
		return ErrStopped
	}
	return nil
}

// Ask puts what it answers in out, unless that is nil.
func (c *Client) Ask(ctx context.Context, method string, params, out any) error {
	ch := make(chan line, 1)
	c.mu.Lock()
	if c.over {
		c.mu.Unlock()
		return ErrStopped
	}
	c.last++
	id := c.last
	c.wait[id] = ch
	c.mu.Unlock()
	forget := func() {
		c.mu.Lock()
		delete(c.wait, id)
		c.mu.Unlock()
	}
	if err := c.send(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		forget()
		return err
	}
	select {
	case l, ok := <-ch:
		switch {
		case !ok:
			return ErrStopped
		case l.Error != nil:
			return errors.New("Codex: " + l.Error.Message)
		case out == nil:
			return nil
		}
		return json.Unmarshal(l.Result, out)
	case <-ctx.Done():
		forget()
		return ctx.Err()
	case <-time.After(30 * time.Second):
		forget()
		return errors.New("Codex didn't answer")
	}
}

// Reply answers what it asked.
func (c *Client) Reply(id json.RawMessage, result any) error {
	return c.send(map[string]any{"id": id, "result": result})
}

// Refuse says that what it asked can't be done here.
func (c *Client) Refuse(id json.RawMessage, why string) error {
	return c.send(map[string]any{"id": id, "error": map[string]any{"code": -32601, "message": why}})
}

func (c *Client) Close() {
	_ = c.in.Close()
	_ = c.cmd.Process.Kill()
}
