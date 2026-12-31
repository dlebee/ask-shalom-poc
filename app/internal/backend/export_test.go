package backend

import (
	"context"
	"time"
)

// Answered is deliver for a call that has just heard to's question; it says why nothing was answered.
func (b *Backend) Answered(ctx context.Context, to PaneRef, text string, doubt bool) (string, error) {
	p, s, err := b.pick(ctx, to)
	if err != nil {
		return "", err
	}
	d, err := b.deliver(ctx, &voiceRun{to: &to, asked: map[PaneRef]string{p: s.Ask}}, text, doubt, Timing{})
	return d.unanswered, err
}

func SetHold(d time.Duration) { holdFor = d }

// Watch does what the app does by itself while it runs.
func (b *Backend) Watch(ctx context.Context) { go b.watch(ctx) }

func (b *Backend) Tell(text string) { b.tell("", text) }

// Manage is what Shalom's manage_session does.
func (b *Backend) Manage(p PaneRef, act string) (string, error) { return b.manage(p, act, "") }

// SayVoice is what its set_voice does.
func (b *Backend) SayVoice(speaker, pace string) (string, error) { return b.setVoice(speaker, pace) }

// Named is the session that words mention.
func (b *Backend) Named(text string) string {
	if p := b.named(text); p != nil {
		return p.Session
	}
	return ""
}

// Seen is an app that knows one agent with these sessions.
func Seen(names ...string) *Backend {
	b := &Backend{fl: &fleet{}}
	a := AgentView{Target: "this-mac", Namespace: "local", Name: "this-mac"}
	for _, n := range names {
		a.Sessions = append(a.Sessions, SessionView{Name: n})
	}
	b.fl.seen = append(b.fl.seen, a)
	return b
}

func (b *Backend) Meant(text string) (string, string, bool) { return b.meant(text) }

func (b *Backend) SetReminder(minutes int) (string, error) { return b.setReminder(minutes) }

func (b *Backend) OpenDoor(dir string, front func()) { b.w.Front = front; b.openDoor(dir) }

// Over has the time of a snoozed session be over.
func (b *Backend) Over(p PaneRef) {
	_, _ = b.st.update(func(s *Settings) { s.Snoozed = snoozed(s.Snoozed, p.key(), time.Now().Add(-time.Second).UnixMilli()) })
}

// Later has the last reminder be d longer ago.
func (b *Backend) Later(d time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reminded.at = b.reminded.at.Add(-d)
}

func SetOtherLook(d time.Duration) { otherLook = d }
