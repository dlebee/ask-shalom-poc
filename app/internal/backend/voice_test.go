package backend_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/app/internal/fake"
	"github.com/dlebee/ask-shalom-poc/shalom"
)

// voice is one the test talks through: say what is heard, read what is spoken.
type voice struct {
	mu     sync.Mutex
	in     chan shalom.Transcript
	spoken []string
	cut    []string
	slow   time.Duration
	off    bool
}

func (v *voice) Listen(ctx context.Context) (<-chan shalom.Transcript, error) {
	out, in := make(chan shalom.Transcript), make(chan shalom.Transcript, 16)
	v.mu.Lock()
	v.in = in
	v.mu.Unlock()
	go func() {
		defer close(out)
		for {
			select {
			case t := <-in:
				out <- t
			case <-ctx.Done():
				for len(in) > 0 {
					out <- <-in
				}
				return
			}
		}
	}()
	return out, nil
}

func (v *voice) Mute(on bool) { v.mu.Lock(); v.off = on; v.mu.Unlock() }

func (v *voice) hear(text string, final bool) { v.in <- shalom.Transcript{Text: text, Final: final} }

func (v *voice) Speak(ctx context.Context, text string) error {
	v.mu.Lock()
	v.spoken = append(v.spoken, text)
	d := v.slow
	v.mu.Unlock()
	select {
	case <-time.After(d):
	case <-ctx.Done():
		v.mu.Lock()
		v.cut = append(v.cut, text)
		v.mu.Unlock()
	}
	return ctx.Err()
}

func (v *voice) wait(t *testing.T, n int) string {
	t.Helper()
	for range 300 {
		v.mu.Lock()
		if len(v.spoken) >= n {
			defer v.mu.Unlock()
			return v.spoken[n-1]
		}
		v.mu.Unlock()
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("only heard %q", v.spoken)
	return ""
}

var holdOnce sync.Once // tests side by side share it

func setup(t *testing.T) (*backend.Backend, *voice, func(agent, session string) string) {
	holdOnce.Do(func() { backend.SetHold(300 * time.Millisecond) })
	w, v := fake.Wiring(true), &voice{}
	w.Voice = v
	b, err := backend.New(w, filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"personal", "gluwa"} { // fake clusters
		if _, err := b.AddTarget(backend.ConfigFile{Path: "fake", Platform: "kevaso"}, c); err != nil {
			t.Fatal(err)
		}
	}
	return b, v, func(agent, session string) string {
		for _, a := range b.Agents() {
			for _, s := range a.Sessions {
				if a.Name == agent && s.Name == session {
					return s.State
				}
			}
		}
		return "?"
	}
}

func ref(t *testing.T, b *backend.Backend, agent, session string) *backend.PaneRef {
	for _, a := range b.Agents() {
		if a.Name == agent {
			return &backend.PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: agent, Session: session}
		}
	}
	t.Fatalf("no agent %s", agent)
	return nil
}

// A call to an agent whose only session needs you: the question is said first, only a plain yes to
// that question approves it, and then the answer is spoken.
func TestCallApproves(t *testing.T) {
	b, v, state := setup(t)
	if err := b.StartListening("call", ref(t, b, "reviewer", "")); err != nil {
		t.Fatal(err)
	}
	defer b.StopVoice()
	if q := v.wait(t, 1); !strings.HasPrefix(q, "reviewer needs you. Merge PR #12?") || !strings.HasSuffix(q, "Yes or no?") {
		t.Fatalf("%q", q)
	}
	v.hear("Yes, but wait for the docs", true)
	if q := v.wait(t, 2); !strings.HasPrefix(q, "I didn't send that") || state("reviewer", "pr-12") != "needs-you" {
		t.Fatalf("%q, %s", q, state("reviewer", "pr-12"))
	}
	v.hear("Yes.", true)
	if a := v.wait(t, 3); !strings.Contains(a, "Merged into main.") {
		t.Fatalf("%q", a)
	}
}

// Click to talk gives you the words and sends nothing.
func TestClickToTalk(t *testing.T) {
	b, v, state := setup(t)
	if err := b.StartListening("dictate", ref(t, b, "builder", "docs")); err != nil {
		t.Fatal(err)
	}
	v.hear("Open a", false)
	v.hear("Open a PR.", true)
	v.hear("Thanks", false)
	got, err := b.StopListening()
	if err != nil || got != "Open a PR. Thanks" || state("builder", "docs") != "idle" {
		t.Fatalf("%q %v %s", got, err, state("builder", "docs"))
	}
}

// Words must never reach a session's approval menu.
func TestSendDirectNotIntoMenu(t *testing.T) {
	b, _, state := setup(t)
	to := *ref(t, b, "reviewer", "pr-12")
	if state("reviewer", "pr-12") != "needs-you" {
		t.Skip("the demo session isn't waiting")
	}
	if err := b.SendDirect(to, "1 more thing"); err == nil || state("reviewer", "pr-12") != "needs-you" {
		t.Fatalf("%v %s", err, state("reviewer", "pr-12"))
	}
	if _, err := b.SendToAgent(to, "1 more thing"); err == nil {
		t.Fatal("SendToAgent got through")
	}
}

func TestDropSendsNothing(t *testing.T) {
	b, v, state := setup(t)
	_ = b.StartListening("dictate", ref(t, b, "builder", "docs"))
	v.hear("delete everything", true)
	b.StopVoice()
	if e, err := b.StopListening(); e != "" || err != nil || state("builder", "docs") != "idle" {
		t.Fatalf("%v %v %s", e, err, state("builder", "docs"))
	}
}

// Talking over an answer stops it at once, and your next sentence is the one that counts.
func TestInterrupt(t *testing.T) {
	b, v, _ := setup(t)
	v.slow = 20 * time.Second
	if err := b.StartListening("call", nil); err != nil {
		t.Fatal(err)
	}
	defer b.StopVoice()
	v.hear("anything waiting on me?", true)
	first := v.wait(t, 1)
	cut := func() []string {
		time.Sleep(100 * time.Millisecond)
		v.mu.Lock()
		defer v.mu.Unlock()
		return slices.Clone(v.cut)
	}
	v.hear("", false)
	v.hear("Uh huh.", false)
	v.hear("Uh huh.", true)
	v.in <- shalom.Transcript{Text: "Brel on the stove at", Unclear: true}
	v.in <- shalom.Transcript{Text: "Brel on the stove at noon", Unclear: true, Final: true}
	if c := cut(); len(c) > 0 {
		t.Fatalf("cut %q", c)
	}
	v.hear("", false)
	v.hear("show me", false)
	if c := cut(); !slices.Equal(c, []string{first}) {
		t.Fatalf("cut %q, said %q", c, first)
	}
	v.hear("show me builder's test output", true)
	v.wait(t, 2)
}

func TestReadAloudSetting(t *testing.T) {
	b, v, _ := setup(t)
	if _, err := b.Send("anything waiting on me?"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if len(v.spoken) != 0 {
		t.Fatalf("spoke %q with the setting off", v.spoken)
	}
	s := b.Info().Settings.Voice
	s.ReadAloud = true
	if _, err := b.SetVoice(s); err != nil {
		t.Fatal(err)
	}
	e, _ := b.Send("anything waiting on me?")
	if got := v.wait(t, 1); got == "" || !strings.Contains(e[1].Text, strings.Split(got, "\n")[0]) {
		t.Fatalf("%q", got)
	}
	_ = b.SendDirect(*ref(t, b, "builder", "docs"), "fix the typo")
	if got := v.wait(t, 2); !strings.Contains(got, "Waiting for your next message") {
		t.Fatalf("%q", got)
	}
}

// A yes that may not have been the owner's approves nothing.
func TestDoubtfulYes(t *testing.T) {
	b, _, state := setup(t)
	to := ref(t, b, "builder", "docs")
	if err := b.SendDirect(*to, "open a pr for it"); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if state("builder", "docs") == "needs-you" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if why, err := b.Answered(t.Context(), *to, "Yes.", true); err != nil || why == "" || state("builder", "docs") != "needs-you" {
		t.Fatalf("%q %v %s", why, err, state("builder", "docs"))
	}
	if why, err := b.Answered(t.Context(), *to, "Yes.", false); err != nil || why != "" || state("builder", "docs") == "needs-you" {
		t.Fatalf("%q %v %s", why, err, state("builder", "docs"))
	}
}

// On a call your words are held: more of them join in, and TakeBack sends nothing.
func TestHold(t *testing.T) {
	b, v, state := setup(t)
	defer b.StopVoice()
	if err := b.StartListening("call", ref(t, b, "builder", "docs")); err != nil {
		t.Fatal(err)
	}
	v.hear("delete it", true)
	time.Sleep(100 * time.Millisecond)
	b.TakeBack()
	time.Sleep(700 * time.Millisecond)
	if s := state("builder", "docs"); s != "idle" {
		t.Fatalf("taken back, but %s", s)
	}
	v.hear("write the", true)
	time.Sleep(100 * time.Millisecond)
	v.hear("", false)
	time.Sleep(600 * time.Millisecond) // still talking, past the hold
	if s := state("builder", "docs"); s != "idle" {
		t.Fatalf("sent half a sentence: %s", s)
	}
	v.hear("changelog", true)
	for range 40 {
		if state("builder", "docs") != "idle" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("never sent")
}

// On a call, an agent that has just started is said out loud, without anybody asking.
func TestCallSaysStarted(t *testing.T) {
	b, v, _ := setup(t)
	b.Watch(t.Context())
	if err := b.StartListening("call", nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.StopVoice)
	if _, err := b.CreateAgent(backend.CreateAgentRequest{Target: b.Agents()[0].Target, Name: "fresh", Program: "claude"}); err != nil {
		t.Fatal(err)
	}
	if got := v.wait(t, 1); !strings.HasPrefix(got, "fresh has started.") {
		t.Fatalf("%q", got)
	}
	v.hear("ask fresh to say hello", true) // and the call goes on
	if got := v.wait(t, 2); got == "" {
		t.Fatal("nothing said")
	}
}

func (v *voice) all() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.spoken)
}

// A noise stops what is being said, so that you can speak. When it turns out to be nothing, it is said again.
func TestNoiseLosesNothing(t *testing.T) {
	b, v, _ := setup(t)
	v.slow = time.Second
	if err := b.StartListening("call", nil); err != nil {
		t.Fatal(err)
	}
	defer b.StopVoice()
	v.hear("anything waiting on me?", true)
	first := v.wait(t, 1)
	v.hear("", false)
	v.hear("", true)
	time.Sleep(1500 * time.Millisecond)
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(v.cut) > 0 || !slices.Equal(v.spoken, []string{first}) {
		t.Fatalf("cut %q, said %q", v.cut, v.spoken)
	}
}

// The answer to something you asked is said once, also when you said something else meanwhile.
func TestAnswerSaidOnce(t *testing.T) {
	for _, more := range []bool{false, true} {
		t.Run(map[bool]string{false: "waiting", true: "moved on"}[more], func(t *testing.T) {
			t.Parallel()
			b, v, _ := setup(t)
			b.Watch(t.Context())
			time.Sleep(300 * time.Millisecond) // it knows the sessions
			if err := b.StartListening("call", nil); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(b.StopVoice)
			v.hear("ask builder to write the docs in session docs", true)
			v.wait(t, 1)
			if more {
				v.hear("anything waiting on me?", true)
			}
			count := func() (n int) {
				for _, s := range v.all() {
					if strings.Contains(s, "Waiting for your next message") {
						n++
					}
				}
				return n
			}
			for i := 0; count() == 0; i++ {
				if i == 200 {
					t.Fatalf("never said: %q", v.all())
				}
				time.Sleep(100 * time.Millisecond)
			}
			time.Sleep(3 * time.Second) // the watcher looks every 2
			if n := count(); n != 1 {
				t.Fatalf("said %d times: %q", n, v.all())
			}
		})
	}
}

func TestTiming(t *testing.T) {
	b, v, _ := setup(t)
	if err := b.StartListening("call", nil); err != nil {
		t.Fatal(err)
	}
	defer b.StopVoice()
	v.in <- shalom.Transcript{Text: "anything waiting on me?", Final: true, Took: 700 * time.Millisecond}
	v.wait(t, 1)
	c := b.Chat()
	tm := c[len(c)-1].Timing
	if tm == nil || tm.Heard != 700 || tm.Held < 250 || tm.Held > 900 || tm.Agent != 0 {
		t.Fatalf("%+v", tm)
	}
}

// Two agents that have news at the same time are told about in one go.
func TestNewsTogether(t *testing.T) {
	b, v, _ := setup(t)
	if err := b.StartListening("call", nil); err != nil {
		t.Fatal(err)
	}
	defer b.StopVoice()
	b.Tell("builder answered. All green.")
	b.Tell("reviewer needs you. Merge it?")
	if got := v.wait(t, 1); got != "2 agents have news." {
		t.Fatalf("%q", got)
	}
	b.Tell("builder answered. All green.")
	if got := v.wait(t, 2); got != "builder answered. All green." {
		t.Fatalf("%q", got)
	}
}

// A message that went to an agent says what its routing was made of.
func TestRoutingSplit(t *testing.T) {
	b, _, _ := setup(t)
	b.Agents()
	es, err := b.Send("ask builder to tidy the docs")
	if err != nil {
		t.Fatal(err)
	}
	e := es[len(es)-1]
	if e.Route == nil || e.Route.Dir != "to" || e.Route.Agent != "builder" || e.Timing == nil {
		t.Fatalf("%+v", e)
	}
	if now := b.Current(); now == nil || now.Agent != "builder" || now.Session != e.Route.Session {
		t.Fatalf("the current session is %+v", now)
	}
	if tm := e.Timing; tm.Look+tm.Think+tm.Pass > tm.Route+2 {
		t.Fatalf("%+v", tm)
	}
}

// Muted lasts until it is turned off or the call ends, and never reaches the next one.
func TestMute(t *testing.T) {
	b, v, _ := setup(t)
	off := func() bool { v.mu.Lock(); defer v.mu.Unlock(); return v.off }
	if b.Mute(true) == nil || off() {
		t.Error("muted without a call")
	}
	if err := b.StartListening("call", nil); err != nil {
		t.Fatal(err)
	}
	defer b.StopVoice()
	for _, on := range []bool{true, false, true} {
		if err := b.Mute(on); err != nil || off() != on {
			t.Error(on, err)
		}
	}
	b.StopVoice()
	if off() {
		t.Error("still muted after hanging up")
	}
	if err := b.StartListening("dictate", nil); err != nil {
		t.Fatal(err)
	}
	if b.Mute(true) == nil || off() {
		t.Error("muted while dictating")
	}
}

// On a call with a session, who has it is answered here: the session doesn't know.
func TestCallSaysOwner(t *testing.T) {
	b, _, _ := setup(t)
	if _, err := b.AddComputer(); err != nil {
		t.Fatal(err)
	}
	to := ref(t, b, "this-mac", "Checkout fix, take two")
	if says, err := b.Answered(t.Context(), *to, "Who owns this session?", false); err != nil || !strings.Contains(says, "Ask Shalom has") {
		t.Fatalf("%q %v", says, err)
	}
	to = ref(t, b, "this-mac", "Checkout bug")
	if says, err := b.Answered(t.Context(), *to, "Is this session owned by Claude Desktop or by Shalom?", false); err != nil || !strings.Contains(says, "Claude Desktop has") {
		t.Fatalf("%q %v", says, err)
	}
}
