package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/localvoice"
	"github.com/dlebee/ask-shalom-poc/shalom/cli"
)

// codex is a voice call with GPT through Codex's app-server, with the owner's own ChatGPT sign-in. The
// interface is marked experimental (thread/realtime). With that sign-in the sound goes over WebRTC, which the
// page does: it takes the microphone from here (/live/sound) and plays the answer. The words come back here.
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

const codexPrompt = `You are Shalom, talking with a software developer in a live voice call. Answer in one or two short sentences, yourself.
Never delegate: you have no tools here and can't see, run, note or change anything, so never say that you did or will. If they ask for that, say they have to
do it themselves. If you aren't sure what they said, ask.
They talk about panes, silos, pods, ports, nodes, caches, commits, pull requests, Kevaso, Claude, Grok and Codex.`

func startCodex(said func(string, json.RawMessage)) (*codex, error) {
	bin, err := cli.Find("codex")
	if err != nil {
		return nil, errors.New("Codex isn't installed on this Mac")
	}
	dir, err := os.MkdirTemp("", "voicelab-codex-") // an empty folder, so it sees no project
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
		"clientInfo":   map[string]any{"name": "shalom-voice-lab", "title": "Shalom Voice Lab", "version": "0.1"},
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
		if l.Method == "turn/started" { // it handed the sentence to the coding agent all the same: not here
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

// call starts the voice session for the page's WebRTC offer. The answer comes as thread/realtime/sdp.
func (c *codex) call(offer string) error {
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
		"clientManagedHandoffs": true, "prompt": codexPrompt, "transport": map[string]any{"type": "webrtc", "sdp": offer}})
	return err
}

func (c *codex) close() {
	c.mu.Lock()
	t := c.thread
	c.mu.Unlock()
	if t != "" { // hang up, so the call doesn't go on without us
		done := make(chan struct{})
		go func() { defer close(done); c.ask("thread/realtime/stop", map[string]any{"threadId": t}) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
	_ = c.in.Close()
	_ = c.cmd.Process.Kill()
	_ = c.cmd.Wait()
	_ = os.RemoveAll(c.dir)
}

// phone is a call as the page needs it.
type phone struct {
	c      *codex
	answer chan string // the WebRTC answer, or closed when there will be none

	mu    sync.Mutex
	sound []float32
	more  chan struct{} // closed when there is more sound
}

func (p *phone) add(f []float32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.sound) < keepAudio {
		p.sound = append(p.sound, f...)
	}
	close(p.more)
	p.more = make(chan struct{})
}

// from gives the sound after n samples, as 16-bit base64, waiting a moment for some. n < 0 starts now.
func (p *phone) from(ctx context.Context, n int) map[string]any {
	limit := time.After(time.Second)
	for {
		p.mu.Lock()
		if n < 0 || n > len(p.sound) {
			n = len(p.sound)
		}
		x, more := p.sound[n:], p.more
		p.mu.Unlock()
		if len(x) >= localvoice.Rate/25 {
			b := make([]byte, 2*len(x))
			for i, s := range x {
				v := int16(max(-1, min(1, s)) * 32767)
				b[2*i], b[2*i+1] = byte(v), byte(uint16(v)>>8)
			}
			return map[string]any{"next": n + len(x), "pcm": base64.StdEncoding.EncodeToString(b)}
		}
		select {
		case <-more:
		case <-limit:
			return map[string]any{"next": n, "pcm": ""}
		case <-ctx.Done():
			return map[string]any{"next": n, "pcm": ""}
		}
	}
}

// talk is a live conversation in which GPT both hears and answers.
func (v *live) talk(ctx context.Context, l *lab) {
	defer v.set(func() { v.On, v.Phase, v.Partial = false, "ended", ""; v.stop(); v.save() })
	fail := func(err error) {
		v.set(func() { v.Problem = strings.ReplaceAll(err.Error(), "for Ask Shalom", "for Shalom Voice Lab") })
	}
	p := &phone{answer: make(chan string, 1), more: make(chan struct{})}
	w := &script{v: v}
	c, err := startCodex(func(method string, params json.RawMessage) {
		switch method {
		case "thread/realtime/sdp":
			var s struct{ SDP string }
			_ = json.Unmarshal(params, &s)
			select {
			case p.answer <- s.SDP:
			default:
			}
		case "thread/realtime/error", "error":
			var s struct {
				Message string
				Error   struct{ Message string }
			}
			_ = json.Unmarshal(params, &s)
			fail(errors.New("Codex: " + s.Message + s.Error.Message))
		case "thread/tokenUsage/updated": // of the coding agent, which has nothing to do here
			var s struct {
				TokenUsage struct{ Total struct{ TotalTokens int } }
			}
			_ = json.Unmarshal(params, &s)
			log.Printf("the coding agent used %d tokens", s.TokenUsage.Total.TotalTokens)
		case "turn/started":
			log.Print("a sentence was handed to the coding agent; stopping it")
		case "thread/realtime/closed", "gone":
			v.end()
		default:
			w.take(method, params, time.Now())
		}
	})
	if err != nil {
		fail(err)
		return
	}
	defer c.close()
	p.c = c
	src := tap{l.open(false), func(f []float32) {
		p.add(f)
		v.set(func() { v.Level = max(v.Level*0.8, rms(f)) })
	}}
	in, err := src.Open(ctx)
	if err != nil {
		fail(err)
		return
	}
	v.set(func() { v.phone = p })
	for range in {
	}
	<-ctx.Done()
	p.mu.Lock()
	audio := p.sound
	p.mu.Unlock()
	if len(audio) > 0 {
		if err := os.WriteFile(v.path+".wav", localvoice.WAV(audio), 0o600); err != nil {
			log.Print(err)
		}
	}
}

func rms(f []float32) float64 {
	var sum float64
	for _, s := range f {
		sum += float64(s) * float64(s)
	}
	return math.Sqrt(sum / float64(max(1, len(f))))
}

// connect passes the page's offer on, and gives GPT's answer.
func (v *live) connect(offer string) (string, error) {
	v.mu.Lock()
	p := v.phone
	v.mu.Unlock()
	if p == nil {
		return "", errors.New("not ready yet")
	}
	if err := p.c.call(offer); err != nil {
		v.set(func() { v.Problem = err.Error(); v.stop() })
		return "", err
	}
	select {
	case s := <-p.answer:
		return s, nil
	case <-time.After(30 * time.Second):
		return "", errors.New("Codex didn't answer")
	}
}

// script turns what both sides say into turns. The two can overlap.
type script struct {
	v        *live
	his, our *turn // still being said
	last     *turn // what the owner said last
	heard    time.Time
}

func (w *script) take(method string, params json.RawMessage, now time.Time) {
	if method != "thread/realtime/transcript/delta" && method != "thread/realtime/transcript/done" {
		return
	}
	var s struct{ Role, Delta, Text string }
	if json.Unmarshal(params, &s) != nil {
		return
	}
	done := strings.HasSuffix(method, "done")
	v := w.v
	v.set(func() {
		add := func() *turn {
			t := &turn{ID: len(v.Turns), Sure: true, Steps: []word{}}
			v.Turns = append(v.Turns, t)
			return t
		}
		if s.Role == "user" {
			if w.his == nil {
				w.his = add()
				w.last = w.his
			}
			t := w.his
			if done {
				t.Heard, w.his, v.Partial = strings.TrimSpace(s.Text), nil, ""
				t.Meant, t.Done = t.Heard, true
				t.score()
				v.save()
				if v.Phase == "hearing" {
					v.Phase = "thinking"
				}
				return
			}
			t.Heard = strings.TrimLeft(t.Heard+s.Delta, " ")
			t.Meant, w.heard = t.Heard, now
			v.Partial, v.Phase = t.Heard, "hearing"
			return
		}
		if w.our == nil {
			if w.our = w.last; w.our == nil || w.our.Answer != "" {
				w.our = add()
			}
			if !w.heard.IsZero() {
				w.our.Ms = now.Sub(w.heard).Milliseconds()
			}
		}
		if done {
			w.our.Answer, w.our.Done, w.our = strings.TrimSpace(s.Text), true, nil
			if v.Phase = "listening"; w.his != nil {
				v.Phase = "hearing"
			}
			v.save()
			return
		}
		w.our.Answer = strings.TrimLeft(w.our.Answer+s.Delta, " ")
		v.Phase = "speaking"
	})
}
