// Package gptlive holds voice calls with GPT Live through Codex's app-server, with the owner's own ChatGPT
// sign-in: GPT hears, answers small talk and speaks, and hands every request over to Shalom.
package gptlive

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/localvoice"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/cli"
)

// codex is one app-server. Its voice interface is marked experimental (thread/realtime; codex-cli 0.180.0).
// With a ChatGPT sign-in the sound goes over WebRTC, which the window does; the words come here.
type codex struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	dir  string
	said func(method string, params json.RawMessage) // called in order

	mu     sync.Mutex
	last   int
	wait   map[int]chan codexLine
	thread string
}

type codexLine struct {
	ID     *int
	Method string
	Params json.RawMessage
	Result json.RawMessage
	Error  *struct{ Message string }
}

func startCodex(said func(string, json.RawMessage)) (*codex, error) {
	bin, err := cli.Find("codex")
	if err != nil {
		return nil, errors.New("Codex isn't installed on this Mac")
	}
	dir, err := os.MkdirTemp("", "askshalom-codex-") // an empty folder, so it sees no project
	if err != nil {
		return nil, err
	}
	c := &codex{dir: dir, said: said, wait: map[int]chan codexLine{}, cmd: exec.Command(bin, "app-server")}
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
	go c.read(out)
	if _, err := c.ask("initialize", map[string]any{
		"clientInfo":   map[string]any{"name": "ask-shalom", "title": "Ask Shalom", "version": "0.1"},
		"capabilities": map[string]any{"experimentalApi": true},
	}); err != nil {
		c.close()
		return nil, err
	}
	return c, c.send(map[string]any{"method": "initialized"})
}

func (c *codex) read(out io.Reader) {
	s := bufio.NewScanner(out)
	s.Buffer(nil, 64<<20)
	for s.Scan() {
		var l codexLine
		if json.Unmarshal(s.Bytes(), &l) != nil {
			continue
		}
		if l.Method == "" && l.ID != nil {
			c.mu.Lock()
			ch := c.wait[*l.ID]
			delete(c.wait, *l.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- l
			}
			continue
		}
		if l.Method == "turn/started" { // Codex would have its coding agent do what is handed over; Shalom does it
			var p struct {
				ThreadID string
				Turn     struct{ ID string }
			}
			_ = json.Unmarshal(l.Params, &p)
			go c.ask("turn/interrupt", map[string]any{"threadId": p.ThreadID, "turnId": p.Turn.ID})
		}
		c.said(l.Method, l.Params)
	}
	c.said("gone", nil)
}

func (c *codex) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = c.in.Write(append(b, '\n'))
	return err
}

func (c *codex) ask(method string, params any) (json.RawMessage, error) {
	ch := make(chan codexLine, 1)
	c.mu.Lock()
	c.last++
	id := c.last
	c.wait[id] = ch
	c.mu.Unlock()
	if err := c.send(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return nil, errors.New("Codex stopped")
	}
	select {
	case l := <-ch:
		if l.Error != nil {
			return nil, errors.New("Codex: " + l.Error.Message)
		}
		return l.Result, nil
	case <-time.After(30 * time.Second):
		return nil, errors.New("Codex didn't answer")
	}
}

// call starts the voice session for the window's WebRTC offer. The answer comes as thread/realtime/sdp.
func (c *codex) call(offer, prompt string, before []map[string]string) error {
	r, err := c.ask("thread/start", map[string]any{"ephemeral": true, "sandbox": "read-only", "approvalPolicy": "never", "cwd": c.dir,
		"baseInstructions": "You only carry a voice call.", "developerInstructions": "Do nothing."})
	if err != nil {
		return err
	}
	var t struct{ Thread struct{ ID string } }
	if err := json.Unmarshal(r, &t); err != nil {
		return err
	}
	c.mu.Lock()
	c.thread = t.Thread.ID
	c.mu.Unlock()
	_, err = c.ask("thread/realtime/start", map[string]any{"threadId": t.Thread.ID, "version": "v3", "outputModality": "audio", "includeStartupContext": false,
		"clientManagedHandoffs": true, "delegationAckFiller": false, "prompt": prompt, "initialItems": before, "transport": map[string]any{"type": "webrtc", "sdp": offer}})
	return err
}

func (c *codex) on() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.thread
}

// say has GPT tell the owner text.
func (c *codex) say(text string) bool {
	t := c.on()
	if t == "" {
		return false
	}
	_, err := c.ask("thread/realtime/appendSpeech", map[string]any{"threadId": t, "text": text})
	return err == nil
}

// hangUp ends the call, so that it doesn't go on without us.
func (c *codex) hangUp() {
	c.mu.Lock()
	t := c.thread
	c.thread = ""
	c.mu.Unlock()
	if t != "" {
		done := make(chan struct{})
		go func() { defer close(done); c.ask("thread/realtime/stop", map[string]any{"threadId": t}) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
}

func (c *codex) close() {
	c.hangUp()
	_ = c.in.Close()
	_ = c.cmd.Process.Kill()
	_ = c.cmd.Wait()
	_ = os.RemoveAll(c.dir)
}

// phone is the sound of a call, as the window needs it.
type phone struct {
	mu    sync.Mutex
	sound []float32     // what GPT may hear, the last of it
	base  int           // samples dropped before that
	start int           // where the next call begins in it
	more  chan struct{} // closed when there is more sound
}

func (p *phone) add(f []float32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sound = append(p.sound, f...)
	if k := len(p.sound) - 120*localvoice.Rate; k > 0 { // two minutes are plenty for a call to catch up
		k += 60 * localvoice.Rate
		p.sound = append(make([]float32, 0, 130*localvoice.Rate), p.sound[k:]...)
		p.base += k
	}
	close(p.more)
	p.more = make(chan struct{})
}

// now has the next call begin with what is heard from now on.
func (p *phone) now() {
	p.mu.Lock()
	p.start = p.base + len(p.sound)
	p.mu.Unlock()
}

// from gives the sound after n samples, as 16-bit base64, waiting a moment for some. n < 0 is where the call begins.
func (p *phone) from(ctx context.Context, n int) shalom.LiveSound {
	limit := time.After(time.Second)
	for {
		p.mu.Lock()
		if n < 0 {
			n = p.start
		}
		n = min(max(n, p.base), p.base+len(p.sound))
		x, more := slices.Clone(p.sound[n-p.base:min(len(p.sound), n-p.base+localvoice.Rate/10)]), p.more
		p.mu.Unlock()
		if len(x) >= localvoice.Rate/25 {
			b := make([]byte, 2*len(x))
			for i, s := range x {
				v := int16(max(-1, min(1, s)) * 32767)
				b[2*i], b[2*i+1] = byte(v), byte(uint16(v)>>8)
			}
			return shalom.LiveSound{Next: n + len(x), PCM: base64.StdEncoding.EncodeToString(b)}
		}
		select {
		case <-more:
		case <-limit:
			return shalom.LiveSound{Next: n}
		case <-ctx.Done():
			return shalom.LiveSound{Next: n}
		}
	}
}
