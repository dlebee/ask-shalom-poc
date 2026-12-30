package gptlive

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/dlebee/ask-shalom-poc/app/internal/localvoice"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/cli"
)

// Live is a shalom.LiveCaller.
type Live struct {
	ear   *localvoice.Voice
	muted atomic.Bool

	mu  sync.Mutex
	now *call
}

func New(ear *localvoice.Voice) *Live { return &Live{ear: ear} }

func (l *Live) Problem() string {
	if _, err := cli.Find("codex"); err != nil {
		return "Needs Codex on this Mac, signed in with ChatGPT."
	}
	return ""
}

const prompt = `You are Shalom, the voice of an app that runs a software developer's coding agents. You are on a live voice call with them.
The backend is the only thing that knows and can do anything: it lists the agents and their sessions, tells what they are doing, sends them work, approves or declines what they ask, and opens panes and files. You know nothing about them yourself.
Delegate every request or question about agents, sessions, code, files, panes or work to the backend, at once and in the user's own words. So too every yes or no to a question the backend had you ask. Say nothing while it works. Never say that something was done, sent or found until the backend has told you so; then say what it told you, briefly, and add nothing. What an agent asks permission for you say completely.
Only small talk and general knowledge you answer yourself, in one or two short sentences. If you aren't sure what they said, ask.
They talk about panes, silos, pods, ports, nodes, caches, commits, pull requests, Kevaso, Claude, Grok and Codex.`

// wakeWord finds "Shalom" where one would call somebody: among a sentence's first words. The other
// spellings are what speech models make of it.
var wakeWord = regexp.MustCompile(`(?i)^\W*(\w+\W+){0,3}(sh?[aou]ll?[aou]m|chalom|shalome)\b`)

// farewell ends a call.
var farewell = regexp.MustCompile(`(?i)\b(good ?bye|bye|good night|hang up|that's all),?( (for now|now|thanks|thank you|sh?[aou]ll?[aou]m))*\W*$`)

// hangUpAfter is how long nobody says anything before it hangs up, unless LiveCall.Quiet says: calls cost by the minute.
const hangUpAfter = time.Minute

type call struct {
	shalom.LiveCall
	c      *codex
	p      phone
	answer chan string // to the window's offer
	stop   context.CancelFunc
	muted  *atomic.Bool

	mu     sync.Mutex
	st     shalom.LiveState
	told   string    // the last phase given to State
	since  time.Time // the call was connected
	total  time.Duration
	active time.Time // something was last said
	loud   time.Time // GPT was last heard
	bye    time.Time // when to hang up after a goodbye
	err    error
	mine   string // being said by the owner
	theirs string // and by GPT
}

// set changes the state and tells it.
func (k *call) set(f func()) {
	k.mu.Lock()
	defer k.mu.Unlock()
	f()
	k.st.Time = k.total
	if !k.since.IsZero() {
		k.st.Time += time.Since(k.since)
	}
	if k.told != k.st.Phase {
		k.told = k.st.Phase
		k.State(k.st)
	}
}

func (k *call) ring() { // with k.mu held
	k.st.Ring++
	k.st.On, k.st.Phase, k.active = true, "calling", time.Now()
}

func (k *call) down() { // with k.mu held
	if !k.since.IsZero() {
		k.total += time.Since(k.since)
	}
	k.since, k.bye, k.mine, k.theirs = time.Time{}, time.Time{}, "", ""
	k.st.On, k.st.Phase = false, "waiting"
	if !k.Wait && !k.muted.Load() {
		k.stop()
	}
}

func (k *call) fail(err error) {
	k.set(func() {
		if k.err == nil {
			k.err = err
		}
	})
	k.stop()
}

func (l *Live) Call(ctx context.Context, o shalom.LiveCall) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if o.Quiet <= 0 {
		o.Quiet = hangUpAfter
	}
	k := &call{LiveCall: o, answer: make(chan string, 1), stop: cancel, muted: &l.muted, p: phone{more: make(chan struct{})}}
	k.set(func() { k.st.Phase = "opening" })
	in, err := l.ear.Ear(ctx)
	if err != nil {
		return err
	}
	drain := func() {
		cancel()
		for range in {
		}
	}
	defer drain()
	if k.c, err = startCodex(k.event); err != nil {
		return err
	}
	defer k.c.close()
	l.mu.Lock()
	l.now = k
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		if l.now == k {
			l.now = nil
		}
		l.mu.Unlock()
	}()
	k.set(k.ring) // calling was asked for with a click; later calls with the word

	was := true
	spot := localvoice.NewSpot(l.ear.Words, wakeWord.MatchString, func(from int) {
		k.p.mu.Lock()
		k.p.start = from
		k.p.mu.Unlock()
		k.set(k.ring)
	})
	for f := range in {
		if ctx.Err() != nil {
			break
		}
		on, over := false, false
		k.set(func() {
			speaks := time.Since(k.loud) < 700*time.Millisecond
			if k.st.On && !speaks && (time.Since(k.active) > k.Quiet && time.Since(k.loud) > k.Quiet || !k.bye.IsZero() && time.Since(k.bye) > 0) {
				k.down()
				over = true
			}
			on = k.st.On
		})
		if over {
			go k.c.hangUp()
		}
		k.p.add(f)
		if was && !on {
			spot.Reset()
		}
		was = on
		if on || l.ear.Aloud() {
			spot.Skip(len(f))
			continue
		}
		for _, x := range localvoice.Frames(f) {
			spot.Push(x)
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.err
}

func (l *Live) current() *call {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.now
}

func (l *Live) Connect(offer string) (string, error) {
	k := l.current()
	if k == nil {
		return "", errors.New("there is no call")
	}
	select { // of an earlier call
	case <-k.answer:
	default:
	}
	before := []map[string]string{}
	for _, b := range k.Before() {
		role := "assistant"
		if b.Mine {
			role = "user"
		}
		before = append(before, map[string]string{"role": role, "text": b.Text})
	}
	p := prompt
	if len(k.Names) > 0 {
		p += "\nNames you may hear: " + strings.Join(k.Names, ", ") + "."
	}
	if k.With != "" {
		p += "\nThis call is with the agent " + k.With + ": delegate everything they say but a goodbye."
	}
	if err := k.c.call(offer, p, before); err != nil {
		k.fail(err)
		return "", err
	}
	select {
	case s := <-k.answer:
		k.set(func() {
			if k.st.Phase == "calling" {
				k.st.Phase, k.since, k.active = "listening", time.Now(), time.Now()
			}
		})
		return s, nil
	case <-time.After(20 * time.Second):
		err := errors.New("Codex didn't answer")
		k.fail(err)
		return "", err
	}
}

func (l *Live) Sound(from int, loud bool) shalom.LiveSound {
	k := l.current()
	if k == nil {
		return shalom.LiveSound{Next: from}
	}
	if loud {
		k.set(func() { k.loud = time.Now() })
	}
	return k.p.from(context.Background(), from)
}

func (l *Live) Mute(on bool) { l.muted.Store(on) }

func (l *Live) Resume() {
	k := l.current()
	if k == nil {
		return
	}
	k.set(func() {
		if k.st.On {
			k.active = time.Now() // not hung up right away for the silence there was
		} else if k.st.Phase == "waiting" {
			k.p.now()
			k.ring()
		}
	})
}

func (l *Live) Say(text string) bool {
	k := l.current()
	if k == nil {
		return false
	}
	k.mu.Lock()
	on := !k.since.IsZero()
	if on {
		k.active = time.Now()
	}
	k.mu.Unlock()
	return on && k.c.say(text)
}

// event takes what Codex reports.
func (k *call) event(method string, params json.RawMessage) {
	var s struct {
		ThreadID, SDP, Message, Role, Delta, Text string
		Error                                     struct{ Message string }
		Item                                      json.RawMessage
	}
	_ = json.Unmarshal(params, &s)
	switch method {
	case "gone":
		k.stop()
	case "thread/realtime/sdp":
		select {
		case k.answer <- s.SDP:
		default:
		}
	case "thread/realtime/error", "error":
		k.fail(errors.New("GPT Live: " + s.Message + s.Error.Message))
	case "thread/realtime/closed":
		if s.ThreadID == k.c.on() { // not one we hung up ourselves
			go k.c.hangUp()
			k.set(k.down)
		}
	case "thread/realtime/itemAdded":
		if text, doubt := request(s.Item); text != "" {
			k.set(func() { k.active = time.Now(); k.Ask(text, doubt) })
		}
	case "thread/realtime/transcript/delta", "thread/realtime/transcript/done":
		k.said(s.Role == "user", s.Delta, s.Text, strings.HasSuffix(method, "done"))
	}
}

func (k *call) said(mine bool, delta, text string, done bool) {
	k.set(func() {
		if !k.st.On { // the last words of a call that is over
			return
		}
		k.active = time.Now()
		words, phase := &k.theirs, "answering"
		if mine {
			words, phase = &k.mine, "hearing"
		}
		if !done {
			*words = strings.TrimLeft(*words+delta, " ")
			k.st.Phase = phase
			k.Said(shalom.LiveLine{Mine: mine, Text: *words}, false)
			return
		}
		*words, k.st.Phase = "", "listening"
		text = strings.TrimSpace(text)
		switch {
		case mine && farewell.MatchString(text):
			k.bye = time.Now().Add(6 * time.Second) // time for a goodbye back
		case mine:
			k.bye = time.Time{}
		case !k.bye.IsZero():
			k.bye = time.Now().Add(time.Second)
		}
		if text != "" {
			k.Said(shalom.LiveLine{Mine: mine, Text: text}, true)
		}
	})
}

// request reads what GPT hands over, "" if item is something else. It is in doubt when it has words the owner
// wasn't heard to say: good enough to ask an agent something, not to approve what one wants to do.
func request(item json.RawMessage) (text string, doubt bool) {
	var h struct {
		Type   string
		Input  string                        `json:"input_transcript"`
		Active []struct{ Role, Text string } `json:"active_transcript"`
	}
	if json.Unmarshal(item, &h) != nil || h.Type != "handoff_request" {
		return "", false
	}
	heard := map[string]bool{}
	for _, t := range h.Active {
		if t.Role == "user" {
			for _, w := range words(t.Text) {
				heard[w] = true
			}
		}
	}
	for _, w := range words(h.Input) {
		doubt = doubt || !heard[w]
	}
	return strings.TrimSpace(h.Input), doubt
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}
