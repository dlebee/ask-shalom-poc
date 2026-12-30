package backend

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/target"
)

func (p PaneRef) key() string { return p.Target + "/" + p.Namespace + "/" + p.Agent + "/" + p.Session }

// agents are all there are now, with the sessions put away here marked.
func (b *Backend) agents(ctx context.Context) []AgentView {
	st := b.st.get()
	agents := b.fl.agents(ctx, st.Targets)
	for _, a := range agents {
		for i := range a.Sessions {
			s := &a.Sessions[i]
			k := PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: s.Name}.key()
			since := func(at int64) bool { return at > 0 && s.Active <= at }
			s.Archived = since(st.Archived[k])
			if s.Done = since(st.Done[k]) && !atWork(s.State); s.Done {
				s.Waiting = ""
			}
			b.standing(st, k, a.Computer, s)
			if !s.own {
				s.Doing = b.doingNow(k, s.State)
			}
			if until := st.Snoozed[k]; until > time.Now().UnixMilli() {
				s.Snoozed, s.Waiting, s.Unseen = until, "", false
			}
		}
	}
	return agents
}

func atWork(state string) bool {
	return state == string(v1.SessionRunning) || state == string(v1.SessionNeedsYou)
}

// SetDone says that the user is done with a session for now, or not after all. It is as if it hadn't been used
// lately, until something happens in it. The session isn't told.
func (b *Backend) SetDone(p PaneRef, done bool) error {
	if done {
		for _, a := range b.agents(context.Background()) {
			for _, s := range a.Sessions {
				if p != (PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: s.Name}) {
					continue
				}
				if atWork(s.State) {
					return fmt.Errorf("%s is still at work, or asks you something", s.Name)
				}
				if s.Waiting != "" && s.judged { // Shalom shouldn't bring it up either
					if err := b.Handled(p); err != nil {
						return err
					}
				}
			}
		}
	}
	_, err := b.st.update(func(s *Settings) { s.Done, s.Snoozed = marked(s.Done, p, done), snoozed(s.Snoozed, p.key(), 0) })
	if err == nil {
		b.emit(EventAgents, b.agents(context.Background()))
	}
	return err
}

// marked is all with p set to now, or without it. What is long ago makes no difference any more.
func marked(all map[string]int64, p PaneRef, on bool) map[string]int64 {
	out, now := map[string]int64{}, time.Now()
	for k, at := range all {
		if k != p.key() && (at == notSeen || now.Sub(time.UnixMilli(at)) < 60*24*time.Hour) {
			out[k] = at
		}
	}
	if on {
		out[p.key()] = now.UnixMilli()
	}
	return out
}

// Archive puts a session away: in its own program when that has an archive, as Claude Desktop does, else in this
// app only, where it goes on to exist. The id, for Unarchive, is empty then.
func (b *Backend) Archive(p PaneRef) (string, error) {
	id, err := "", error(target.ErrArchiveHere)
	sc, open := b.sessions(p)
	if open != nil {
		return "", open
	}
	defer sc.Close()
	if a, ok := sc.(target.Archiver); ok {
		id, err = a.Archive(context.Background(), p.Session)
	}
	if errors.Is(err, target.ErrArchiveHere) {
		id, err = "", b.putAway(p, true)
	}
	if err == nil {
		b.emit(EventAgents, b.agents(context.Background()))
	}
	return id, err
}

// Unarchive brings one back, by the id that Archive gave.
func (b *Backend) Unarchive(p PaneRef, id string) error {
	if id == "" {
		if err := b.putAway(p, false); err != nil {
			return err
		}
	} else {
		sc, err := b.sessions(p)
		if err != nil {
			return err
		}
		defer sc.Close()
		a, ok := sc.(target.Archiver)
		if !ok {
			return target.ErrArchiveHere
		}
		if err := a.Unarchive(context.Background(), id); err != nil {
			return err
		}
	}
	b.emit(EventAgents, b.agents(context.Background()))
	return nil
}

func (b *Backend) putAway(p PaneRef, away bool) error {
	_, err := b.st.update(func(s *Settings) {
		all := maps.Clone(s.Archived)
		if all == nil {
			all = map[string]int64{}
		}
		delete(all, p.key())
		if away {
			all[p.key()] = time.Now().UnixMilli()
		}
		s.Archived = all
	})
	return err
}
