package backend

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/background"
	"github.com/dlebee/ask-shalom-poc/shalom/router"
	"github.com/dlebee/ask-shalom-poc/shalom/tools"
)

type (
	Transcript = shalom.Transcript
	VoiceSetup = shalom.VoiceSetup
)

// VoiceState is what the message box and the call bar show.
type VoiceState struct {
	Mode  string `json:"mode"`           // "", dictate, call
	Phase string `json:"phase"`          // on a GPT call also opening, calling, hearing, waiting; else listening, holding (what you said, just before it goes), sending, working, answering
	Text  string `json:"text,omitempty"` // what is held
	// To is who you're talking to: nil is Shalom, no session is the agent.
	To   *PaneRef `json:"to"`
	Note string   `json:"note,omitempty"` // something that went wrong, or that it waits for
	// Ring counts the calls to GPT. While On, the window carries the sound of the last one.
	Ring int  `json:"ring"`
	On   bool `json:"on"`
	// Heard is how long it took to have your last words once you stopped talking, in milliseconds.
	Heard int64 `json:"heard,omitempty"`
	// Muted: the call goes on, but doesn't hear you.
	Muted bool `json:"muted"`
}

type voiceRun struct {
	cancel  context.CancelFunc
	mode    string
	phase   string
	note    string
	to      *PaneRef
	heard   string // finished sentences
	partial string // the one being said
	dropped bool
	pending string      // on a call: your words, held for holdFor before they go
	talking bool        // you are saying more
	lastAt  time.Time   // when you last said something
	news    chan string // on a call: what to say when there is a quiet moment
	hold    func()      // takes the held words back
	done    chan struct{}
	// asked is the question each session had when you heard it: a yes answers that one and no later
	// one.
	asked  map[PaneRef]string
	live   shalom.LiveState // of a call with GPT
	took   time.Duration    // to have your last words once you stopped talking
	saying string           // what is being spoken
	muted  bool
	awake  time.Time // when you last talked with it: soon after, it needs no wake word
}

func (r *voiceRun) state() VoiceState {
	return VoiceState{Mode: r.mode, Phase: r.phase, To: r.to, Note: r.note, Text: r.pending, Ring: r.live.Ring, On: r.live.On, Heard: r.took.Milliseconds(), Muted: r.muted}
}

func (b *Backend) voiceState() VoiceState {
	if b.voice == nil {
		return VoiceState{}
	}
	return b.voice.state()
}

// setPhase moves run on, if it is still the running one.
func (b *Backend) setPhase(run *voiceRun, phase, note string) {
	b.mu.Lock()
	if b.voice != run {
		b.mu.Unlock()
		return
	}
	run.phase, run.note = phase, note
	st := run.state()
	b.mu.Unlock()
	b.emit(EventVoice, st)
}

// ---- setting up ----

func (b *Backend) VoiceSetup() VoiceSetup {
	if p, ok := b.w.Voice.(shalom.VoicePreparer); ok {
		return p.Setup()
	}
	return VoiceSetup{Ready: true, Missing: []string{}, Percent: -1}
}

// InstallVoice downloads what listening needs. Its progress comes as EventVoiceSetup.
func (b *Backend) InstallVoice() (VoiceSetup, error) {
	p, ok := b.w.Voice.(shalom.VoicePreparer)
	if !ok {
		return b.VoiceSetup(), nil
	}
	err := p.Install(context.Background(), func(int) { b.emit(EventVoiceSetup, p.Setup()) })
	s := p.Setup()
	b.emit(EventVoiceSetup, s)
	return s, err
}

// ---- listening ----

// StartListening starts click to talk ("dictate": your words fill the message box, until StopListening) or
// a live call ("call": every finished sentence is sent and its answer spoken, until StopVoice). to is
// who you're talking to: nil is Shalom, a session gets your words straight, an agent without a session
// picks the one that fits.
func (b *Backend) StartListening(mode string, to *PaneRef) error {
	if mode != "dictate" && mode != "call" {
		return errors.New("mode is dictate or call")
	}
	b.StopVoice()
	b.StopSpeaking()
	if h, ok := b.w.Voice.(shalom.VoiceHinter); ok {
		h.Hint(b.names())
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &voiceRun{cancel: cancel, mode: mode, phase: "listening", to: to, done: make(chan struct{}), news: make(chan string, 8), asked: map[PaneRef]string{}}
	if mode == "call" && b.st.get().Voice.Engine == GPTLive {
		if p := b.LiveProblem(); p != "" {
			cancel()
			return errors.New("GPT Live: " + p)
		}
		run.phase = "opening"
		b.mu.Lock()
		b.voice = run
		st := run.state()
		b.mu.Unlock()
		b.emit(EventVoice, st)
		go b.liveCall(ctx, run)
		return nil
	}
	ch, err := b.w.Voice.Listen(ctx)
	if err != nil {
		cancel()
		return err
	}
	b.mu.Lock()
	b.voice = run
	st := run.state()
	b.mu.Unlock()
	b.emit(EventVoice, st)
	go func() {
		defer close(run.done)
		if mode == "call" {
			b.call(ctx, run, ch)
			return
		}
		for tr := range ch {
			b.hear(run, tr)
		}
	}()
	return nil
}

// names are what people say that a speech model can't guess.
func (b *Backend) names() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []string{"Shalom"}
	for k := range b.last { // target/namespace/agent/session
		if p := strings.Split(k, "/"); len(p) == 4 {
			out = append(out, p[2], p[3])
		}
	}
	slices.Sort(out)
	out = slices.Compact(out)
	return out[:min(len(out), 40)]
}

func (b *Backend) hear(run *voiceRun, tr Transcript) {
	if tr.Dropped != "" { // only to show
		b.emit(EventTranscript, tr)
		return
	}
	b.mu.Lock()
	run.talking, run.lastAt = !tr.Final, time.Now()
	if run.dropped {
		b.mu.Unlock()
		return
	}
	run.partial = tr.Text
	if tr.Final && tr.Text != "" {
		run.took = tr.Took
	}
	if tr.Final {
		run.heard, run.partial = strings.TrimSpace(run.heard+" "+tr.Text), ""
	}
	if run.mode == "dictate" {
		tr.Text = strings.TrimSpace(run.heard + " " + run.partial)
	} else {
		run.heard = ""
		tr.Text = strings.TrimSpace(run.pending + " " + tr.Text)
	}
	b.mu.Unlock()
	b.emit(EventTranscript, tr)
}

// lastWord is how much longer it listens after the click that stops it: people click on their last word.
const lastWord = 250 * time.Millisecond

// StopListening ends click to talk and returns what you said. Nothing is sent: that is yours to do.
func (b *Backend) StopListening() (string, error) {
	b.mu.Lock()
	run := b.voice
	b.mu.Unlock()
	if run == nil || run.mode == "call" {
		return "", nil
	}
	since := time.Now()
	time.Sleep(lastWord)
	run.cancel()
	<-run.done
	defer b.endVoice(run)
	b.mu.Lock()
	defer b.mu.Unlock()
	if run.dropped {
		return "", nil
	}
	text := strings.TrimSpace(run.heard + " " + run.partial)
	b.dictated = heardWords{text, time.Since(since)}
	return text, nil
}

func (b *Backend) endVoice(run *voiceRun) {
	b.mu.Lock()
	if b.voice != run {
		b.mu.Unlock()
		return
	}
	b.voice = nil
	b.deafen(false)
	b.mu.Unlock()
	b.emit(EventVoice, VoiceState{})
}

// Mute has a call not hear you, until it is turned off or the call ends. You still hear it, and what you said before
// goes on its way.
func (b *Backend) Mute(on bool) error {
	b.mu.Lock()
	run := b.voice
	if run == nil || run.mode != "call" {
		b.mu.Unlock()
		return errors.New("there is no call")
	}
	if !b.deafen(on) {
		b.mu.Unlock()
		return errors.New("this voice can't be muted")
	}
	run.muted = on
	st := run.state()
	b.mu.Unlock()
	b.emit(EventVoice, st)
	if !on {
		b.ResumeCall()
	}
	return nil
}

// ResumeCall goes on with a call that waits for the wake word.
func (b *Backend) ResumeCall() {
	b.wake()
	if b.w.Live != nil {
		b.w.Live.Resume()
	}
}

func (b *Backend) deafen(on bool) bool {
	if b.w.Live != nil {
		b.w.Live.Mute(on)
	}
	m, ok := b.w.Voice.(shalom.VoiceMuter)
	if ok {
		m.Mute(on)
	}
	return ok
}

// StopVoice hangs up, or drops what is being heard, sending nothing ("never mind", Esc).
func (b *Backend) StopVoice() {
	b.mu.Lock()
	run := b.voice
	if run != nil {
		run.dropped = true
	}
	b.mu.Unlock()
	if run != nil {
		run.cancel()
		b.endVoice(run)
	}
}

// ---- a call ----

// awakeFor is how long after the last words a call needs no wake word, unless VoiceSettings.Awake says.
const awakeFor = 20 * time.Second

// wake has the call listen to whatever is said next.
func (b *Backend) wake() {
	b.mu.Lock()
	run := b.voice
	if run == nil || run.mode != "call" {
		b.mu.Unlock()
		return
	}
	run.awake = time.Now()
	was := run.phase
	b.mu.Unlock()
	if was == "waiting" && b.st.get().Voice.Engine != GPTLive {
		b.setPhase(run, "listening", "")
	}
}

// needsWord: what is said now is only for the call if it calls Shalom.
func (b *Backend) needsWord(run *voiceRun) bool {
	v := b.st.get().Voice
	if !v.Word {
		return false
	}
	long := time.Duration(v.Awake) * time.Second
	if v.Awake == 0 {
		long = awakeFor
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	switch run.phase {
	case "answering", "holding", "sending":
		return false
	}
	return time.Since(run.awake) > long
}

// call runs turns while it keeps listening: a sound from you stops the answer being spoken, and a
// new sentence replaces the wait for the last one's answer. The agent itself keeps working.
func (b *Backend) call(ctx context.Context, run *voiceRun, ch <-chan Transcript) {
	type turn struct {
		cancel context.CancelFunc
		sent   chan struct{} // your words have been delivered
	}
	sent := make(chan struct{})
	close(sent)
	cur := turn{cancel: func() {}, sent: sent}
	start := func(text string, doubt bool) {
		cur.cancel()
		if text != "" { // more of what is still held goes with it
			b.mu.Lock()
			run.pending = strings.TrimSpace(run.pending + " " + text)
			text = run.pending
			b.mu.Unlock()
		}
		before := cur.sent
		tctx, cancel := context.WithCancel(ctx)
		cur = turn{cancel: cancel, sent: make(chan struct{})}
		go func(t turn) {
			<-before // one message at a time, in the order you said them
			b.turn(tctx, run, text, doubt, t.sent)
		}(cur)
	}
	if run.to != nil {
		start("", false) // a question already waiting is said first
	}
	b.wake()                      // it was called with a click
	cut := ""                     // what a sound stopped us saying
	since, called := false, false // the sentence being said began while it was awake; it was only called
	over := false                 // the sentence being said is over an answer, and has not stopped it
	tk := time.NewTicker(300 * time.Millisecond)
	defer tk.Stop()
	for {
		var tr Transcript
		var ok bool
		select {
		case tr, ok = <-ch:
		case <-tk.C: // news waits until nobody is talking or working on something
			b.mu.Lock()
			listens := run.phase == "listening" || run.phase == "waiting"
			quiet := listens && !run.talking && run.pending == ""
			b.mu.Unlock()
			if to := map[bool]string{true: "waiting", false: "listening"}[b.needsWord(run)]; quiet {
				b.rest(run, to)
			}
			select {
			case <-cur.sent:
			default:
				quiet = false // your words are on their way
			}
			if quiet && called {
				called = false
				cur.cancel()
				tctx, cancel := context.WithCancel(ctx)
				cur.cancel = cancel
				go func() {
					b.sayIn(tctx, run)("Yes?", "")
					b.mu.Lock()
					run.awake = time.Now().Add(awakeFor) // also where it is needed every time
					b.mu.Unlock()
				}()
				continue
			}
			if quiet && len(run.news) > 0 {
				tctx, cancel := context.WithCancel(ctx)
				cur.cancel()
				cur.cancel = cancel
				b.mu.Lock()
				run.saying = ""
				b.mu.Unlock()
				b.setPhase(run, "answering", "")
				go func() {
					if s := b.gather(tctx, run, <-run.news); s != "" {
						b.sayIn(tctx, run)(s, "")
					} else if b.isAnswering(run) {
						b.setPhase(run, "listening", "")
					}
				}()
			}
			continue
		}
		if !ok {
			break
		}
		if tr.Dropped == "" {
			// Awake when a sentence begins is awake until its end.
			if !since && b.needsWord(run) && !shalom.WakeWord(tr.Text) {
				continue // for somebody else
			}
			since = !tr.Final
			if tr.Final && tr.Text != "" {
				b.wake()
				if b.st.get().Voice.Word && shalom.WakeWord(tr.Text) {
					if tr.Text = shalom.AfterWake(tr.Text); tr.Text == "" {
						called, cut = true, ""
					}
				}
			}
		}
		if tr.Dropped == "" && !called {
			b.mu.Lock()
			speaking, saying := run.phase == "answering", run.saying
			b.mu.Unlock()
			over = over || speaking
			reply := tr.Final && !speaking && !tr.Unclear && !listens.MatchString(tr.Text) // it was done before you were
			if over && !interrupts(tr, saying) && !reply {                                 // it goes on reading
				over = !tr.Final
				b.hear(run, Transcript{Final: tr.Final})
				continue
			}
			if tr.Final && onlyStop(tr.Text) && (over || cut != "") { // that was all it was for
				over, cut = false, ""
				cur.cancel()
				b.hear(run, Transcript{Final: true})
				continue
			}
			over = false
		}
		b.hear(run, tr)
		if tr.Dropped != "" {
			continue
		}
		if !tr.Final {
			b.mu.Lock()
			speaking, saying := run.phase == "answering", run.saying
			b.mu.Unlock()
			if speaking {
				cut = saying
				cur.cancel()
			}
			continue
		}
		b.mu.Lock()
		dropped := run.dropped
		b.mu.Unlock()
		if tr.Text != "" && !dropped {
			start(tr.Text, tr.Doubt)
		} else if cut != "" { // it was only a noise: say it again
			select {
			case run.news <- cut:
			default:
			}
		}
		cut = ""
	}
	cur.cancel()
}

// rest shows whether a call that has nothing to do listens, or waits for the wake word.
func (b *Backend) rest(run *voiceRun, phase string) {
	b.mu.Lock()
	change := run.phase != phase && (run.phase == "listening" || run.phase == "waiting")
	note := run.note
	b.mu.Unlock()
	if change {
		b.setPhase(run, phase, note)
	}
}

// tell says something nobody asked for just now: into the call if there is one, else aloud if that is on.
func (b *Backend) tell(key, text string) {
	b.mu.Lock()
	run := b.voice
	b.mu.Unlock()
	if run != nil && run.mode == "call" {
		select {
		case run.news <- text:
		default:
		}
		return
	}
	b.aloud(key, func() string { return text })
}

// gatherFor is how long it waits for more news before it tells the first.
const gatherFor = 1200 * time.Millisecond

// gather is first and what else came in meanwhile, as one update. When you start talking it puts them all
// back, for the next quiet moment, and gives "".
func (b *Backend) gather(ctx context.Context, run *voiceRun, first string) string {
	news := []string{first}
	over := time.After(gatherFor)
	for more := true; more; {
		select {
		case s := <-run.news:
			news = append(news, s)
		case <-over:
			more = false
		case <-ctx.Done():
			more = false
		}
	}
	text := first
	if len(news) > 1 && ctx.Err() == nil {
		dctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		var one string
		m, err := b.background(background.News)
		if m != nil {
			one, err = router.Digest(dctx, m, news)
		}
		if err != nil || one == "" { // then one after another
			for i := range news {
				news[i] = spoken(news[i])
			}
			one = strings.Join(news, " ")
		}
		text = one
	}
	if ctx.Err() == nil {
		return text
	}
	for _, s := range news {
		select {
		case run.news <- s:
		default:
		}
	}
	return ""
}

// sayIn speaks in a call until ctx ends, and then listens again.
func (b *Backend) sayIn(ctx context.Context, run *voiceRun) func(s, note string) {
	return func(s, note string) {
		if s = spoken(s); s != "" && ctx.Err() == nil {
			b.mu.Lock()
			run.saying = s
			b.mu.Unlock()
			b.setPhase(run, "answering", note)
			if err := b.w.Voice.Speak(ctx, s); err != nil && ctx.Err() == nil {
				note = "It can't speak: " + err.Error()
			}
		}
		if ctx.Err() == nil || b.isAnswering(run) {
			b.mu.Lock()
			run.awake = time.Now() // you may answer that
			b.mu.Unlock()
			b.setPhase(run, "listening", note)
		}
	}
}

// turn delivers text and speaks what comes back. With no text it only says what is waiting.
func (b *Backend) turn(ctx context.Context, run *voiceRun, text string, doubt bool, sent chan struct{}) {
	say := b.sayIn(ctx, run)
	if text == "" {
		close(sent)
		if p, s, err := b.pick(ctx, *run.to); err == nil && s.State == "needs-you" {
			say(b.question(run, p, s), s.Ask)
		}
		return
	}
	b.mu.Lock()
	tm := Timing{Heard: run.took.Milliseconds()}
	b.mu.Unlock()
	since := time.Now()
	if !b.held(ctx, run) {
		close(sent)
		return
	}
	tm.Held = time.Since(since).Milliseconds()
	b.setPhase(run, "sending", "")
	d, err := b.deliver(ctx, run, text, doubt, tm)
	close(sent)
	b.outcome(ctx, run, d, err, say, func() { b.setPhase(run, "working", "") })
}

// outcome says what came of a delivery, and waits for the agent's answer if one is working on it.
func (b *Backend) outcome(ctx context.Context, run *voiceRun, d delivery, err error, say func(s, note string), working func()) {
	switch {
	case err != nil:
		say("That didn't work.", err.Error())
	case d.unanswered != "":
		say(d.unanswered, d.unanswered)
	case d.pane == nil && d.follow == nil:
		say(d.reply, "")
	default:
		p := d.pane
		if p == nil {
			p = d.follow
		}
		// Until this gives up, the answer is this call's to say. Afterwards the watcher says it (refresh).
		leave := b.willSay(paneKey(*p))
		defer leave(false)
		if d.follow != nil { // Shalom passed it on: stay for the answer, unless you say something else
			d.pane = d.follow
			say("Sent to "+b.called(*d.pane)+".", "")
			if ctx.Err() != nil {
				return
			}
		}
		working()
		s, err := b.waitTurn(ctx, *d.pane)
		leave(ctx.Err() == nil && err == nil)
		switch {
		case ctx.Err() != nil:
		case err != nil:
			say("I lost the connection to "+d.pane.Agent+".", err.Error())
		case s.State == "needs-you":
			say(b.question(run, *d.pane, s), s.Ask)
		case s.State == "failed":
			say(d.pane.Agent+" failed.", s.Ask)
		default:
			say(b.lastAnswer(ctx, *d.pane), "")
			if ctx.Err() == nil {
				b.Seen(*d.pane)
			}
		}
	}
}

// holdFor is how long a call shows your words before they go, so you can take them back.
var holdFor = 1200 * time.Millisecond

// held waits while the words can still be taken back or added to. True: they go now.
func (b *Backend) held(ctx context.Context, run *voiceRun) bool {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	b.mu.Lock()
	run.hold = func() { run.pending = ""; cancel() }
	b.mu.Unlock()
	b.setPhase(run, "holding", "")
	since := time.Now()
	for {
		select {
		case <-ctx.Done():
			b.mu.Lock()
			back := run.pending == ""
			b.mu.Unlock()
			if back { // else more of your words are taking over
				b.setPhase(run, "listening", "")
			}
			return false
		case <-time.After(50 * time.Millisecond):
		}
		b.mu.Lock()
		// Saying more waits for the end of it, which starts the hold again. A sound that turned out to be
		// nothing doesn't keep it for ever.
		wait := time.Since(since) < holdFor || run.talking && time.Since(run.lastAt) < 5*time.Second
		if !wait && ctx.Err() == nil {
			run.pending, run.hold = "", nil
			b.mu.Unlock()
			return true
		}
		b.mu.Unlock()
	}
}

// TakeBack drops the words a call is about to send.
func (b *Backend) TakeBack() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.voice != nil && b.voice.hold != nil {
		b.voice.hold()
		b.voice.hold = nil
	}
}

func (b *Backend) isAnswering(run *voiceRun) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return run.phase == "answering"
}

const signIn = "sign in:"

// question is what a waiting session asks, said aloud, and remembers that you heard it.
func (b *Backend) question(run *voiceRun, p PaneRef, s SessionView) string {
	if strings.HasPrefix(s.Ask, signIn) {
		return b.called(p) + " has to be signed in first."
	}
	b.mu.Lock()
	run.asked[p] = s.Ask
	b.mu.Unlock()
	return b.called(p) + " needs you. " + session.Aloud(s.Ask) + ". Yes or no?"
}

// delivery is where your words went.
type delivery struct {
	entries    []ChatEntry // Shalom's chat
	reply      string      // Shalom's answer
	pane       *PaneRef    // or the session now working on it
	follow     *PaneRef    // the session Shalom passed it on to
	unanswered string      // or why a waiting question is still open
}

func (b *Backend) deliver(ctx context.Context, run *voiceRun, text string, doubt bool, tm Timing) (delivery, error) {
	toShalom := func(text string) (delivery, error) {
		entries, err := b.send(text, tm)
		for _, e := range entries {
			b.emit(EventChat, e)
		}
		d := delivery{entries: entries}
		if len(entries) == 2 {
			d.reply = entries[1].Text
			if r := entries[1].Route; r != nil && r.Dir == "to" && r.Session != "" && entries[1].Ask == nil && len(entries[1].Also) == 0 { // several: the watcher tells about each
				d.follow = &PaneRef{Target: r.Target, Namespace: r.Namespace, Agent: r.Agent, Session: r.Session}
			}
		}
		return d, err
	}
	if run.to == nil {
		return toShalom(text)
	}
	p, s, err := b.pick(ctx, *run.to)
	if errors.Is(err, errNoOneSession) {
		return toShalom("Ask " + run.to.Agent + ": " + text)
	}
	if err != nil {
		return delivery{}, err
	}
	if ref, _ := b.ref(p.Target); isComputer(ref) && asksOwner(text) { // the session itself doesn't know
		return delivery{unanswered: session.OwnerWords(s.Owner)}, nil
	} else if act, all, title := asksManage(text); act != "" && (isComputer(ref) || act == "snooze") { // nor can it do this
		at := p
		if all {
			at.Session = tools.AllSessions
		}
		says, err := b.manage(at, act, title)
		if err != nil {
			says = strings.TrimSuffix(err.Error(), ".") + "."
		}
		return delivery{unanswered: says}, nil
	} else if model, effort := asksModel(text); model+effort != "" {
		says, err := b.switchModel(p, model, effort)
		if err != nil {
			says = strings.TrimSuffix(err.Error(), ".") + "."
		}
		return delivery{unanswered: says}, nil
	}
	b.mu.Lock()
	asked := run.asked[p]
	b.mu.Unlock()
	if asked == "" || asked != s.Ask { // else it may be the answer
		if other := b.named(text); router.AsksSession(text) || router.AboutStatus(text) && (other != nil || ofIt.MatchString(text)) {
			if now := b.Current(); other == nil && (now == nil || *now != p) {
				b.SetCurrent(p) // it is what "it" means here
			}
			return toShalom(text)
		}
	}
	if s.State != "needs-you" {
		return delivery{pane: &p}, b.SendDirect(p, text)
	}
	b.mu.Lock()
	asked, known := run.asked[p] // it may have been heard meanwhile
	b.mu.Unlock()
	if strings.HasPrefix(s.Ask, signIn) || !known || asked != s.Ask {
		return delivery{unanswered: b.question(run, p, s)}, nil
	}
	yes, clear := yesNo(text)
	if yes && doubt { // it may not have been the owner
		return delivery{unanswered: "I'm not sure that was you. Say it again a little longer, like: yes, go ahead. Or click Approve."}, nil
	}
	if !clear {
		return delivery{unanswered: "I didn't send that: " + b.called(p) + " is waiting for a yes or a no. " + session.Aloud(s.Ask)}, nil
	}
	return delivery{pane: &p}, b.AnswerSession(p, yes)
}

var (
	stops = regexp.MustCompile(`(?i)^\W*((hey|ok|okay|please|shalom)\W+)*(stop|wait|enough|quiet|silence|shush|cancel|pause|hold on|hang on|never mind|be quiet|shut up|that['’]?s enough)( (it|talking|reading|please|now|shalom|there))*\W*$`)
	// What people say while they listen, and what Whisper makes of a breath.
	listens = regexp.MustCompile(`(?i)^\W*((uh|um|mm+|hm+|mhm|ah|oh|ha|hah|huh|yeah|yep|yes|no|ok|okay|right|all right|alright|sure|i see|got it|thanks|thank you|cool|nice|great|good|wow|bye|so|and|well|you)\W*)+$`)
)

// onlyStop: words that want it quiet and nothing else.
func onlyStop(text string) bool { return stops.MatchString(text) }

// interrupts: what is heard while it says saying is a real phrase, for it to stop at. A sound, a mumble or an "uh huh"
// is not.
func interrupts(tr Transcript, saying string) bool {
	if onlyStop(tr.Text) || strings.EqualFold(strings.Trim(tr.Text, " .,!?"), "shalom") {
		return true
	}
	if _, clear := yesNo(tr.Text); clear && tr.Final && strings.HasSuffix(saying, "Yes or no?") {
		return true
	}
	return !tr.Unclear && len(strings.Fields(tr.Text)) >= 2 && !listens.MatchString(tr.Text)
}

// ofIt: a question for the status is about the session of the call, not about something it works on.
var ofIt = regexp.MustCompile(`(?i)\b(it|this|that|you|your|session)\b|\b(status|progress|update)\W*(now|here|please|\W)*$`)

var errNoOneSession = errors.New("no single session fits")

// pick finds the session a voice target means: the one named, or the agent's only one, else the one
// that needs you, else the one that is running.
func (b *Backend) pick(ctx context.Context, to PaneRef) (PaneRef, SessionView, error) {
	sc, err := b.sessions(to)
	if err != nil {
		return to, SessionView{}, err
	}
	defer sc.Close()
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	list, err := sc.List(ctx)
	if err != nil {
		return to, SessionView{}, err
	}
	found := func(s session.Session) (PaneRef, SessionView, error) {
		to.Session = s.Name
		return to, SessionView{Name: s.Name, State: s.State, Title: s.Title, Ask: s.Ask, Owner: s.Owner}, nil
	}
	if to.Session != "" {
		for _, s := range list {
			if s.Name == to.Session {
				return found(s)
			}
		}
		return to, SessionView{}, fmt.Errorf("%s has no session %s any more", to.Agent, to.Session)
	}
	if len(list) == 1 {
		return found(list[0])
	}
	for _, state := range []string{"needs-you", "running"} {
		if i := slices.IndexFunc(list, func(s session.Session) bool { return s.State == state }); i >= 0 {
			return found(list[i])
		}
	}
	return to, SessionView{}, errNoOneSession
}

// waitTurn waits until the session has stopped working. The session service calls a session running
// from the moment it gets a message.
func (b *Backend) waitTurn(ctx context.Context, p PaneRef) (SessionView, error) {
	failed := 0
	for {
		select {
		case <-ctx.Done():
			return SessionView{}, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
		_, s, err := b.pick(ctx, p)
		switch {
		case err != nil:
			if failed++; failed >= 15 {
				return s, err
			}
		case s.State != "running":
			return s, nil
		default:
			failed = 0
		}
	}
}

var ownerQuestion = regexp.MustCompile(`(?i)^\W*((ok|okay|so|hey|and|wait|shalom|tell me|do you know)\W+)*(` +
	`who(['’]s| is| has|se)? (own(s|ing|er)?|the owner|has|have|got|holding|running|session)\b.*\b(it|this|that|session)|` +
	`(is|are) (it|this|that|you|(this|the) session) (still |now |currently )?((owned|held) by|open in|in|with) (ask )?(shalom|claude|you)\b.*|` +
	`does (ask )?(shalom|claude)( desktop)? (own|have|hold) (it|this|that|(this|the) session)\b.*)\W*$`)

// asksOwner: a short question for who has the session of the call, Claude Desktop or Ask Shalom. Anything longer may
// be work about it.
func asksOwner(text string) bool {
	return len(strings.Fields(text)) <= 16 && ownerQuestion.MatchString(text)
}

const (
	asksTo    = `(?i)^\W*((ok|okay|so|hey|and|now|shalom|please|can you|could you|i want you to|i want to|i['’]d like to|let['’]s)\W+)*`
	oneOf     = `((this|the|that) (claude )?session)`
	everyOne  = `(all( of)?( (the|my|these|claude['’]?s?))?( claude)? sessions|every session|them all|all of them)`
	forNow    = `(\W+(please|now|for now|right now|shalom))*\W*$`
	toClaude  = `( (back )?to claude( desktop)?)`
	fromThere = `( from claude( desktop)?)`
)

// What is asked of the session's menu, on a call with it. Only these plain words: anything else is for the session.
var manageAsks = []struct {
	act string
	all bool
	re  *regexp.Regexp
}{
	{"take_over", true, regexp.MustCompile(asksTo + `(take over ` + everyOne + `|take ` + everyOne + ` over|own ` + everyOne + `)` + fromThere + `?` + forNow)},
	{"take_over", false, regexp.MustCompile(asksTo + `(take over ` + oneOf + fromThere + `?|take ` + oneOf + ` over` + fromThere + `?|take (it|this) over` + fromThere + `|own ` + oneOf + `)` + forNow)},
	{"give_back", true, regexp.MustCompile(asksTo + `give ` + everyOne + `( back` + toClaude + `?|` + toClaude + `)` + forNow)},
	{"give_back", false, regexp.MustCompile(asksTo + `(give ` + oneOf + ` back` + toClaude + `?|give (it|this|` + oneOf + `)` + toClaude + `|give back ` + oneOf + toClaude + `?)` + forNow)},
	{"done", false, regexp.MustCompile(`(?i)^\W*((ok|okay|so|and|shalom)\W+)*(i['’]?m |i am )?(done|finished) with ` + oneOf + forNow + `|` + asksTo + `mark ` + oneOf + ` (as )?done` + forNow)},
	{"archive", false, regexp.MustCompile(asksTo + `archive ` + oneOf + forNow)},
}

var renameAsk = regexp.MustCompile(asksTo + `(?:rename ` + oneOf + ` (?:to|as)|(?:call|name) ` + oneOf + `|change the (?:name|title) of ` + oneOf + ` to) ["“]?(.+?)["”]?[.!]?$`)

// asksManage: what to do with the session of the call, or with all, "" if it asks for nothing of the kind.
func asksManage(text string) (act string, all bool, title string) {
	if n := asksSnooze(text, time.Now()); n > 0 {
		return "snooze", false, fmt.Sprint(n)
	}
	if m := renameAsk.FindStringSubmatch(text); m != nil && len(strings.Fields(m[len(m)-1])) <= 8 {
		return "rename", false, m[len(m)-1]
	}
	for _, m := range manageAsks {
		if m.re.MatchString(text) {
			return m.act, m.all, ""
		}
	}
	return "", false, ""
}

// yesNo reads a spoken answer to a question that lets an agent act. Only a plain yes is a yes:
// "yes, but …" or anything longer is not clear.
func yesNo(text string) (yes, clear bool) {
	t := strings.Join(strings.FieldsFunc(strings.ToLower(strings.ReplaceAll(text, "’", "'")), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r == '\'')
	}), " ")
	switch t {
	case "yes", "yeah", "yep", "yes please", "yes yes", "yes approve", "yes approve it", "approve", "approve it", "approved",
		"yes go ahead", "go ahead", "yes do it", "do it", "yes allow it", "allow it", "allow", "yes it may", "yes you can":
		return true, true
	case "no", "nope", "no no", "no thanks", "no thank you", "not yet", "no not yet", "no don't", "don't", "do not", "don't do it", "no don't do it",
		"decline", "decline it", "reject", "reject it", "no stop", "stop":
		return false, true
	}
	return false, false
}

// ---- reading aloud ----

// ReadAloud speaks text; key comes back in EventSpeaking so its button can show it. ReadAnswer does
// the same with a session's last answer. Both return when it is over; StopSpeaking stops them.
func (b *Backend) ReadAloud(key, text string) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b.mu.Lock()
	if b.speak != nil {
		b.speak()
	}
	b.speakN++
	n := b.speakN
	b.speak = cancel
	b.mu.Unlock()
	b.emit(EventSpeaking, key)
	err := b.w.Voice.Speak(ctx, plain(text))
	b.mu.Lock()
	mine := b.speakN == n
	if mine {
		b.speak = nil
	}
	b.mu.Unlock()
	if mine {
		b.emit(EventSpeaking, "")
	}
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func (b *Backend) ReadAnswer(p PaneRef) error {
	t := b.lastAnswer(context.Background(), p)
	if t == "" {
		return fmt.Errorf("%s hasn't answered anything there yet", p.Agent)
	}
	b.Seen(p)
	return b.ReadAloud(paneKey(p), t)
}

func paneKey(p PaneRef) string { return p.Target + "/" + p.Namespace + "/" + p.Agent + "/" + p.Session }

func (b *Backend) StopSpeaking() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.speak != nil {
		b.speak()
	}
}

// aloud reads an answer by itself when "read answers aloud" is on. A call speaks for itself.
func (b *Backend) aloud(key string, text func() string) {
	b.mu.Lock()
	call := b.voice != nil && b.voice.mode == "call"
	b.mu.Unlock()
	if call || !b.st.get().Voice.ReadAloud {
		return
	}
	go func() {
		if t := spoken(text()); t != "" {
			b.loud.Lock() // after the one being read, not over it
			defer b.loud.Unlock()
			_ = b.ReadAloud(key, t)
		}
	}()
}
