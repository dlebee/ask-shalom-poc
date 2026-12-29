package backend_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/app/internal/fake"
	"github.com/dlebee/ask-shalom-poc/shalom"
)

// gpt is a call the test plays both sides of.
type gpt struct {
	calls   chan shalom.LiveCall
	said    chan string
	down    bool
	muted   atomic.Bool
	resumed atomic.Int32
	err     chan error
}

func (g *gpt) Mute(on bool)                     { g.muted.Store(on) }
func (g *gpt) Resume()                          { g.resumed.Add(1) }
func (g *gpt) Problem() string                  { return "" }
func (g *gpt) Connect(string) (string, error)   { return "", nil }
func (g *gpt) Sound(int, bool) shalom.LiveSound { return shalom.LiveSound{} }
func (g *gpt) Say(t string) bool {
	if g.down {
		return false
	}
	g.said <- t
	return true
}
func (g *gpt) Call(ctx context.Context, c shalom.LiveCall) error {
	g.calls <- c
	select {
	case <-ctx.Done():
		return nil
	case err := <-g.err:
		return err
	}
}

func liveSetup(t *testing.T) (*backend.Backend, *gpt, *voice) {
	w, v := fake.Wiring(true), &voice{}
	g := &gpt{calls: make(chan shalom.LiveCall, 1), said: make(chan string, 16), err: make(chan error, 1)}
	w.Voice, w.Live = v, g
	b, err := backend.New(w, filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddTarget(backend.ConfigFile{Path: "fake", Platform: "kevaso"}, "personal"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SetVoice(backend.VoiceSettings{Engine: backend.GPTLive, Wake: true, LiveCall: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.StopVoice)
	return b, g, v
}

func (g *gpt) next(t *testing.T) string {
	t.Helper()
	select {
	case s := <-g.said:
		return s
	case <-time.After(15 * time.Second):
		t.Fatal("GPT was given nothing to say")
		return ""
	}
}

func chat(b *backend.Backend) (out []string) {
	for _, e := range b.Chat() {
		out = append(out, e.Role+": "+e.Text)
	}
	return out
}

func TestLiveCall(t *testing.T) {
	b, g, v := liveSetup(t)
	if err := b.StartListening("call", nil); err != nil {
		t.Fatal(err)
	}
	c := <-g.calls
	if !c.Wait || c.With != "" {
		t.Fatalf("%+v", c)
	}
	c.State(shalom.LiveState{Phase: "listening", Ring: 1, On: true})
	if s := b.Info().VoiceState; !s.On || s.Ring != 1 || s.Mode != "call" {
		t.Fatalf("%+v", s)
	}

	// A request goes to Shalom once, and its answer to GPT.
	before := len(chat(b))
	c.Ask("What is the reviewer doing?", false)
	c.Said(shalom.LiveLine{Mine: true, Text: "What is the reviewer doing?"}, true)
	first := g.next(t)
	c.Said(shalom.LiveLine{Text: "Reviewer is busy."}, true)
	got := chat(b)[before:]
	if len(got) != 2 || got[0] != "you: What is the reviewer doing?" || first == "" {
		t.Fatalf("%q, chat %q", first, got)
	}

	// Small talk stays with GPT, and is kept in the chat.
	c.Said(shalom.LiveLine{Mine: true, Text: "What is the capital of France?"}, true)
	c.Said(shalom.LiveLine{Text: "Paris."}, true)
	got = chat(b)[before+2:]
	if len(got) != 2 || got[0] != "you: What is the capital of France?" || got[1] != "shalom: Paris." {
		t.Fatalf("chat %q", got)
	}
	if l := c.Before(); len(l) < 4 || l[len(l)-1].Text != "Paris." || !l[len(l)-2].Mine {
		t.Fatalf("%+v", l)
	}

	// Hung up by the time an answer comes: this Mac's voice says it.
	g.down = true
	c.State(shalom.LiveState{Phase: "waiting", Ring: 1, Time: 80 * time.Second})
	if n := b.Info().VoiceState.Note; !strings.Contains(n, "1:20") || !strings.Contains(n, "$0.07") {
		t.Fatal(n)
	}
	c.Ask("What is the reviewer doing?", false)
	if v.wait(t, 1) == "" {
		t.Fatal("nothing said")
	}

	g.err <- errors.New("no more allowance")
	for range 100 {
		if b.Info().VoiceState.Mode == "" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the call didn't end")
}

// A yes GPT made up itself, or that isn't quite what was heard, approves nothing.
func TestLiveApproval(t *testing.T) {
	b, g, _ := liveSetup(t)
	var to *backend.PaneRef
	for _, a := range b.Agents() {
		for _, s := range a.Sessions {
			if s.State == "needs-you" {
				to = &backend.PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: s.Name}
			}
		}
	}
	if to == nil {
		t.Skip("nobody waits in the demo")
	}
	state := func() string {
		for _, a := range b.Agents() {
			for _, s := range a.Sessions {
				if a.Name == to.Agent && s.Name == to.Session {
					return s.State
				}
			}
		}
		return "?"
	}
	if err := b.StartListening("call", to); err != nil {
		t.Fatal(err)
	}
	c := <-g.calls
	c.State(shalom.LiveState{Phase: "listening", Ring: 1, On: true})
	if q := g.next(t); !strings.Contains(q, "Yes or no?") {
		t.Fatal(q)
	}
	c.Ask("Yes", true)
	if a := g.next(t); !strings.Contains(a, "not sure that was you") || state() != "needs-you" {
		t.Fatalf("%q, now %s", a, state())
	}
	c.Ask("Yes, but only the old ones", false)
	if a := g.next(t); !strings.Contains(a, "didn't send that") || state() != "needs-you" {
		t.Fatalf("%q, now %s", a, state())
	}
	c.Ask("Yes, go ahead.", false)
	for range 100 {
		if state() != "needs-you" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("not approved")
}

// A press on Unmute is enough to go on with a call that hung up meanwhile.
func TestUnmuteResumes(t *testing.T) {
	b, g, v := liveSetup(t)
	v.Mute(false)
	if err := b.StartListening("call", nil); err != nil {
		t.Fatal(err)
	}
	<-g.calls
	if err := b.Mute(true); err != nil || !g.muted.Load() || g.resumed.Load() != 0 {
		t.Error(err, g.muted.Load(), g.resumed.Load())
	}
	if err := b.Mute(false); err != nil || g.muted.Load() || g.resumed.Load() != 1 {
		t.Error(err, g.muted.Load(), g.resumed.Load())
	}
	_ = b.Mute(true)
	b.StopVoice()
	if g.muted.Load() {
		t.Error("the next call starts muted")
	}
}
