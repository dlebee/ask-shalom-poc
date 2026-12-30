package backend

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/background"
)

// How far the sessions at work are, for the 3D view. The background model reads what each did; the session itself isn't
// asked and notices nothing. That goes on only while somebody looks.

const (
	followEvery = 30 * time.Second
	lookLasts   = 45 * time.Second // the view says every 20 seconds that it is open
	mostFollow  = 12               // sessions in a round
	countLasts  = 10 * time.Minute // a count that isn't named again
)

type follows struct {
	mu     sync.Mutex
	looked time.Time
	round  time.Time
	of     map[string]followed
	busy   atomic.Bool
}

type followed struct {
	background.Progress
	at      time.Time // when it was found out
	counted time.Time // when its count was
	from    string    // the user's words it works on
	read    string    // what was there to read then
}

// Follow says that the user looks at what goes on. It lasts for a while.
func (b *Backend) Follow() {
	b.follows.mu.Lock()
	defer b.follows.mu.Unlock()
	if time.Since(b.follows.looked) > lookLasts {
		b.follows.round = time.Time{} // they just came: look at once
	}
	b.follows.looked = time.Now()
}

func (b *Backend) followEvery() time.Duration {
	if n := b.st.get().Background.Follow; n > 0 {
		return time.Duration(n) * time.Second
	}
	return followEvery
}

// doingNow is what was found out about a session at work, unless that was too long ago.
func (b *Backend) doingNow(key, state string) *background.Progress {
	if state != string(v1.SessionRunning) {
		return nil
	}
	b.follows.mu.Lock()
	defer b.follows.mu.Unlock()
	f, ok := b.follows.of[key]
	if !ok || f.Text == "" || time.Since(f.at) > 5*time.Minute+2*b.followEvery() {
		return nil
	}
	p := f.Progress
	return &p
}

func (b *Backend) follow(ctx context.Context, agents []AgentView) {
	var at []PaneRef
	for _, a := range agents {
		for _, s := range a.Sessions {
			if s.State == string(v1.SessionRunning) && !s.own && !s.Archived && s.Snoozed == 0 && len(at) < mostFollow {
				at = append(at, PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: s.Name})
			}
		}
	}
	every := b.followEvery()
	b.follows.mu.Lock()
	due := len(at) > 0 && time.Since(b.follows.looked) < lookLasts && time.Since(b.follows.round) >= every
	b.follows.mu.Unlock()
	if !due || !b.follows.busy.CompareAndSwap(false, true) {
		return
	}
	m, err := b.background(background.Doing)
	b.follows.mu.Lock()
	b.follows.round = time.Now()
	if m == nil {
		b.follows.of = nil
	}
	b.follows.mu.Unlock()
	if m == nil || err != nil {
		b.follows.busy.Store(false)
		return
	}
	go func() {
		defer b.follows.busy.Store(false)
		had := map[string]bool{}
		for _, p := range at {
			had[p.key()] = true
			if ctx.Err() != nil {
				return
			}
			if b.lookAt(ctx, m, p) {
				b.emit(EventAgents, b.agents(ctx))
			}
		}
		b.follows.mu.Lock()
		defer b.follows.mu.Unlock()
		for k := range b.follows.of {
			if !had[k] {
				delete(b.follows.of, k)
			}
		}
	}()
}

// lookAt finds out about one session, and says whether anything is new.
func (b *Backend) lookAt(ctx context.Context, m shalom.Model, p PaneRef) bool {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	sc, err := b.sessions(p)
	if err != nil {
		return false
	}
	c, err := sc.Chat(ctx, p.Session)
	sc.Close()
	if err != nil || len(c.Messages) == 0 {
		return false
	}
	key, now := p.key(), followed{at: time.Now()}
	for _, m := range c.Messages {
		if m.Role == session.RoleYou {
			now.from = m.ID
		}
	}
	last := c.Messages[len(c.Messages)-1]
	now.read = fmt.Sprintln(last.ID, len(last.Text), c.Printed, c.Plan)
	b.follows.mu.Lock()
	was := b.follows.of[key]
	if was.read == now.read { // it is still at the same thing
		was.at = now.at
		b.follows.of[key] = was
		b.follows.mu.Unlock()
		return false
	}
	b.follows.mu.Unlock()
	if now.Progress, err = background.Follow(ctx, m, c); err != nil || now.Text == "" {
		return false
	}
	now.counted = now.at
	if now.Total == 0 && was.Total > 0 && was.from == now.from && time.Since(was.counted) < countLasts { // it only did something else in between
		now.Done, now.Total, now.Percent, now.counted = was.Done, was.Total, was.Percent, was.counted
	}
	b.follows.mu.Lock()
	defer b.follows.mu.Unlock()
	if b.follows.of == nil {
		b.follows.of = map[string]followed{}
	}
	b.follows.of[key] = now
	return now.Progress != was.Progress
}

// itself takes what the agent wrote on its pane: it knows best.
func (v *SessionView) itself(s session.Session) {
	if s.State != string(v1.SessionRunning) || s.Note == "" && s.Progress == nil {
		return
	}
	v.own, v.Doing = true, &background.Progress{Text: s.Note}
	if s.Progress != nil {
		v.Doing.Done, v.Doing.Total, v.Doing.Percent = *s.Progress, 100, true
	}
	if s.Count != nil {
		v.Doing.Done, v.Doing.Total, v.Doing.Percent = s.Count.Done, s.Count.Total, false
	}
}
