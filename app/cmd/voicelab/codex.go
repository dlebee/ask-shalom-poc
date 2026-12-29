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
	"regexp"
	"slices"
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
func (c *codex) call(offer string, before []map[string]string) error {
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
		"clientManagedHandoffs": true, "prompt": codexPrompt, "initialItems": before, "transport": map[string]any{"type": "webrtc", "sdp": offer}})
	return err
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

// phone is a call as the page needs it.
type phone struct {
	c      *codex
	answer chan string // the WebRTC answer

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

// from gives the sound after n samples, as 16-bit base64, waiting a moment for some. n < 0 is where the call begins.
func (p *phone) from(ctx context.Context, n int) map[string]any {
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

// wakeWord finds "Shalom" where one would call somebody: among a sentence's first words. The other
// spellings are what speech models make of it.
var wakeWord = regexp.MustCompile(`(?i)^\W*(\w+\W+){0,3}(sh?[aou]ll?[aou]m|chalom|shalome)\b`)

// farewell ends a call.
var farewell = regexp.MustCompile(`(?i)\b(good ?bye|bye|good night|hang up|that's all),?( (for now|now|thanks|thank you|sh?[aou]ll?[aou]m))*\W*$`)

const (
	hangUpAfter = 20 * time.Second // of nobody saying anything
	perMinute   = 0.05             // dollars of the ChatGPT plan's Codex allowance (OpenAI's price list, 2026-12-28)
)

// talk is a live conversation in which GPT both hears and answers. With wake, it is only called once the
// owner says "Shalom", and hung up when nobody talks any more.
func (v *live) talk(ctx context.Context, l *lab, only, wake bool) {
	defer v.set(func() { v.hungUp(); v.On, v.Phase, v.Partial = false, "ended", ""; v.stop(); v.save() })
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
		case "thread/realtime/closed":
			var s struct{ ThreadID string }
			_ = json.Unmarshal(params, &s)
			v.set(func() {
				if s.ThreadID == v.thread { // not one we hung up ourselves
					if v.hungUp(); !wake {
						v.stop()
					}
				}
			})
		case "gone":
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

	var gate *localvoice.Gate
	if only {
		dir, knows, err := l.ears()
		if err != nil {
			fail(err)
			return
		}
		if knows {
			gate = localvoice.NewGate(dir)
		}
		if gate == nil {
			fail(errors.New("Ask Shalom doesn't know your voice yet. Teach it in its settings, or switch off \"Only my voice\""))
			return
		}
	}
	var spot *localvoice.Spot
	if wake {
		i := slices.IndexFunc(l.engines, func(e engine) bool { return e.ID == "parakeet" })
		if i < 0 {
			fail(errors.New("waiting for \"Shalom\" needs Parakeet"))
			return
		}
		e := l.engines[i]
		e.warm()
		spot = localvoice.NewSpot(func(a []float32) string {
			t, err := e.text("", a, false)
			if err != nil {
				log.Print(err)
			}
			return t
		}, wakeWord.MatchString, func(from int) {
			p.mu.Lock()
			p.start = from
			p.mu.Unlock()
			v.set(func() { v.Ring++; v.Calling, v.Phase, v.active = true, "calling", time.Now() })
		})
	}
	var raw []float32
	was := false // on a call at the last frame
	src := tap{l.open(false), func(f []float32) {
		mic, calling := f, false
		v.set(func() {
			v.Level = max(v.Level*0.8, rms(f))
			if v.Phase == "opening" {
				if wake {
					v.Phase = "waiting"
				} else {
					v.Ring, v.Calling, v.Phase, v.active = 1, true, "calling", time.Now()
				}
			}
			talks := time.Since(v.loud) < 700*time.Millisecond
			if v.Calling && wake && !talks && (time.Since(v.active) > hangUpAfter && time.Since(v.loud) > hangUpAfter || !v.bye.IsZero() && time.Since(v.bye) > 0) {
				v.hungUp()
				go c.hangUp()
			}
			calling = v.Calling
		})
		if calling && len(raw) < keepAudio { // nothing is kept of what is said while it waits
			raw = append(raw, mic...)
		}
		mine := rms(f) > 0.01
		if gate != nil {
			f = gate.Push(f)
			mine = gate.Talking()
		}
		if mine {
			v.set(func() { v.spoke = time.Now() })
		}
		p.add(f)
		if spot == nil {
			return
		}
		if was && !calling {
			spot.Reset()
		}
		if was = calling; !calling {
			for x := range slices.Chunk(f, localvoice.Rate/50) {
				spot.Push(x)
			}
		} else {
			spot.Skip(len(f))
		}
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
	if len(raw) > 0 {
		if err := os.WriteFile(v.path+".wav", localvoice.WAV(raw), 0o600); err != nil {
			log.Print(err)
		}
	}
}

// hungUp notes the end of a call. Call it with v.mu held.
func (v *live) hungUp() {
	if !v.since.IsZero() {
		v.secs += time.Since(v.since).Seconds()
	}
	v.Calling, v.Phase, v.Partial, v.since, v.bye, v.thread = false, "waiting", "", time.Time{}, time.Time{}, ""
}

// up notes that the call is connected.
func (v *live) up() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.Phase == "calling" {
		v.Phase, v.since, v.active = "listening", time.Now(), time.Now()
	}
}

func (v *live) onCall() float64 { // with v.mu held
	if v.since.IsZero() {
		return v.secs
	}
	return v.secs + time.Since(v.since).Seconds()
}

// before is what was said in earlier calls, for GPT to go on from.
func (v *live) before() []map[string]string { // with v.mu held
	out := []map[string]string{}
	for _, t := range v.Turns[max(0, len(v.Turns)-12):] {
		if t.Heard != "" {
			out = append(out, map[string]string{"role": "user", "text": t.Heard})
		}
		if t.Answer != "" {
			out = append(out, map[string]string{"role": "assistant", "text": t.Answer})
		}
	}
	return out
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
	p, before := v.phone, v.before()
	v.mu.Unlock()
	if p == nil {
		return "", errors.New("not ready yet")
	}
	select { // of an earlier call
	case <-p.answer:
	default:
	}
	if err := p.c.call(offer, before); err != nil {
		v.set(func() { v.Problem = err.Error(); v.stop() })
		return "", err
	}
	select {
	case s := <-p.answer:
		p.c.mu.Lock()
		t := p.c.thread
		p.c.mu.Unlock()
		v.set(func() { v.thread = t })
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
		if !v.Calling { // the last words of a call that is over
			w.his, w.our = nil, nil
			return
		}
		v.active = now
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
				if farewell.MatchString(t.Heard) {
					v.bye = now.Add(6 * time.Second) // time for a goodbye back
				} else {
					v.bye = time.Time{}
				}
				if v.Phase == "hearing" {
					v.Phase = "thinking"
				}
				return
			}
			t.Heard = strings.TrimLeft(t.Heard+s.Delta, " ")
			t.Meant = t.Heard
			v.Partial, v.Phase = t.Heard, "hearing"
			return
		}
		if w.our == nil {
			if w.our = w.last; w.our == nil || w.our.Answer != "" {
				w.our = add()
			}
			if !v.spoke.IsZero() {
				w.our.Ms = now.Sub(v.spoke).Milliseconds()
			}
		}
		if done {
			w.our.Answer, w.our.Done, w.our = strings.TrimSpace(s.Text), true, nil
			if v.Phase = "listening"; w.his != nil {
				v.Phase = "hearing"
			}
			v.save()
			if !v.bye.IsZero() {
				v.bye = now.Add(time.Second)
			}
			return
		}
		w.our.Answer = strings.TrimLeft(w.our.Answer+s.Delta, " ")
		v.Phase = "speaking"
	})
}
