package backend

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

// GPTLive is the VoiceSettings.Engine for calls with GPT Live.
const GPTLive = "gpt-live"

// perMinute is what such a call takes of the ChatGPT plan's Codex allowance, in dollars (OpenAI's price list,
// 2026-12-28).
const perMinute = 0.05

// LiveProblem says why there can be no call with GPT Live, "" when there can.
func (b *Backend) LiveProblem() string {
	if b.w.Live == nil {
		return "Not in this mode."
	}
	return b.w.Live.Problem()
}

// LiveConnect gives GPT's answer to the window's WebRTC offer. LiveSound is what the window sends it.
func (b *Backend) LiveConnect(offer string) (string, error) {
	if b.w.Live == nil {
		return "", errors.New(b.LiveProblem())
	}
	return b.w.Live.Connect(offer)
}

func (b *Backend) LiveSound(from int, loud bool) shalom.LiveSound {
	if b.w.Live == nil {
		return shalom.LiveSound{Next: from}
	}
	return b.w.Live.Sound(from, loud)
}

// LiveFailed ends a call the window couldn't connect.
func (b *Backend) LiveFailed(why string) { b.liveEnd(why) }

func (b *Backend) liveEnd(why string) {
	b.mu.Lock()
	run := b.voice
	b.mu.Unlock()
	if run == nil {
		return
	}
	run.cancel()
	b.endVoice(run)
	if why != "" {
		b.emit(EventVoice, VoiceState{Note: "The call ended: " + why})
	}
}

// liveCall is a call with GPT: it hears and speaks, and what it hands over goes the way of any spoken
// request (deliver).
func (b *Backend) liveCall(ctx context.Context, run *voiceRun) {
	defer close(run.done)
	type ask struct {
		text  string
		doubt bool
		tm    Timing
	}
	var talked time.Time // when words of yours last came in
	asks := make(chan ask, 32)
	busy, greeted := 0, false
	small, handed := "", false // the last words GPT didn't hand over; or it did, before they were final
	show := func() {           // with b.mu held; gives what to emit
		run.phase = run.live.Phase
		if busy > 0 && run.phase == "listening" {
			run.phase = "working"
		}
		run.note = ""
		if t := run.live.Time; !run.live.On && t > 0 {
			run.note = fmt.Sprintf("%d:%02d on calls, about $%.2f of your ChatGPT plan", int(t.Minutes()), int(t.Seconds())%60, math.Ceil(t.Minutes()*perMinute*100)/100)
		}
	}
	change := func(f func()) {
		b.mu.Lock()
		f()
		show()
		mine, st := b.voice == run, run.state()
		b.mu.Unlock()
		if mine {
			b.emit(EventVoice, st)
		}
	}
	say := func(s, _ string) {
		if s = spoken(s); s == "" || ctx.Err() != nil {
			return
		}
		if !b.w.Live.Say(s) { // it has hung up meanwhile
			_ = b.w.Voice.Speak(ctx, s)
		}
	}
	work := func(f func()) {
		change(func() { busy++ })
		defer change(func() { busy-- })
		f()
	}
	go func() { // one request at a time, in the order they were said
		waits := map[PaneRef]context.CancelFunc{}
		for {
			var a ask
			select {
			case a = <-asks:
			case s := <-run.news:
				say(b.gather(ctx, run, s), "")
				continue
			case <-ctx.Done():
				return
			}
			var d delivery
			var err error
			work(func() { d, err = b.deliver(ctx, run, a.text, a.doubt, a.tm) })
			wctx, cancel := context.WithCancel(ctx)
			if p := d.pane; p != nil || d.follow != nil {
				if p == nil {
					p = d.follow
				}
				if old := waits[*p]; old != nil { // its answer will be to this too
					old()
				}
				waits[*p] = cancel
			}
			go func() {
				defer cancel()
				quiet := func(s, note string) {
					if wctx.Err() == nil {
						say(s, note)
					}
				}
				b.outcome(wctx, run, d, err, quiet, func() {})
			}()
		}
	}()
	c := shalom.LiveCall{Names: b.names(), Wait: b.st.get().Voice.Wake, Quiet: time.Duration(b.st.get().Voice.Quiet) * time.Second, Before: func() []shalom.LiveLine { return b.before(run) }}
	if run.to != nil {
		c.With = run.to.Agent
	}
	meter := &callMeter{b: b}
	defer meter.end()
	c.State = func(s shalom.LiveState) {
		change(func() { run.live = s })
		meter.at(s)
		if s.Phase == "listening" && run.to != nil && !greeted { // a question already waiting is said first
			greeted = true
			go func() {
				if p, s, err := b.pick(ctx, *run.to); err == nil && s.State == "needs-you" {
					say(b.question(run, p, s), "")
				}
			}()
		}
	}
	c.Ask = func(text string, doubt bool) {
		handed, small = small == "", ""
		tm := Timing{Live: true}
		if !talked.IsZero() {
			took := time.Since(talked)
			tm.Heard = took.Milliseconds()
			change(func() { run.took = took })
		}
		select {
		case asks <- ask{text, doubt, tm}:
		default:
		}
	}
	c.Said = func(l shalom.LiveLine, final bool) {
		if l.Mine {
			if !final {
				talked = time.Now()
			}
			b.emit(EventTranscript, Transcript{Text: l.Text, Final: final})
		}
		switch {
		case !final:
		case l.Mine:
			if small = l.Text; handed {
				small = ""
			}
			handed = false
		case small != "" && run.to == nil: // GPT answered by itself
			b.emit(EventChat, b.entry("you", small, nil, nil))
			b.emit(EventChat, b.entry("shalom", l.Text, nil, nil))
			small = ""
		}
	}
	err := b.w.Live.Call(ctx, c)
	b.mu.Lock()
	mine := b.voice == run
	b.mu.Unlock()
	if mine {
		why := ""
		if err != nil {
			why = err.Error()
		}
		b.liveEnd(why)
	}
	run.cancel()
}

// before is the end of the conversation with Shalom, for GPT to go on from.
func (b *Backend) before(run *voiceRun) []shalom.LiveLine {
	if run.to != nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []shalom.LiveLine
	for _, e := range b.chat[max(0, len(b.chat)-10):] {
		t := []rune(e.Text)
		out = append(out, shalom.LiveLine{Mine: e.Role == "you", Text: string(t[:min(len(t), 400)])})
	}
	return out
}
