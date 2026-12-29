package backend

import (
	"context"
	"errors"
	"maps"
	"time"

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
			at := st.Archived[PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: s.Name}.key()]
			s.Archived = at > 0 && s.Active <= at
		}
	}
	return agents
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
