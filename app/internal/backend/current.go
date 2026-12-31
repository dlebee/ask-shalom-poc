package backend

import (
	"context"
	"errors"

	"github.com/dlebee/ask-shalom-poc/target"
)

// Current is the session Shalom takes "it" for, nil before the first.
func (b *Backend) Current() *PaneRef { return b.st.get().Current }

// SetCurrent picks another. Without a session, none is meant unless the user names it.
func (b *Backend) SetCurrent(p PaneRef) {
	if _, err := b.st.update(func(s *Settings) { s.Current = &p }); err == nil {
		b.emit(EventCurrent, p)
	}
}

// turnedTo makes the session that the user has just written to or asked about the current one. Not when they chose to have none.
func (b *Backend) turnedTo(p PaneRef) {
	if now := b.Current(); p.Session != "" && (now == nil || now.Session != "" && *now != p) {
		b.SetCurrent(p)
	}
}

// setScreen is Shalom's set_screen. The panel opens with the session the user named, which small models forget to
// pass on, else with the current one.
func (b *Backend) setScreen(action string) error {
	if action != "open_panel" {
		b.emit(EventScreen, action)
		return nil
	}
	b.mu.Lock()
	said := b.asked
	b.mu.Unlock()
	p := b.named(said)
	if p == nil {
		p = b.Current()
	}
	if p == nil || p.Session == "" {
		return errors.New("no session is the current one. Ask the user which session to open")
	}
	b.turnedTo(*p)
	b.setFocus(*p)
	b.emit(EventOpen, *p)
	return nil
}

// called is what to call a session: one of this computer goes by its name, any other by its agent's.
func (b *Backend) called(p PaneRef) string {
	if ref, _ := b.ref(p.Target); isComputer(ref) && p.Session != "" {
		return p.Session
	}
	return p.Agent
}

// Renamed is a session that goes by another name.
type Renamed struct {
	From PaneRef `json:"from"`
	To   PaneRef `json:"to"`
}

// Rename gives a session another name, in its own program too, which may ask the user first.
func (b *Backend) Rename(p PaneRef, name string) (PaneRef, error) {
	sc, err := b.sessions(p)
	if err != nil {
		return p, err
	}
	defer sc.Close()
	r, ok := sc.(target.Renamer)
	if !ok {
		return p, errors.New("only sessions of this computer can be renamed for now")
	}
	to := p
	if to.Session, err = r.Rename(context.Background(), p.Session, name); err != nil || to == p {
		return p, err
	}
	b.renamed(p, to)
	return to, nil
}

// renamed takes what is known of a session along to its new name.
func (b *Backend) renamed(from, to PaneRef) {
	s, err := b.st.update(func(s *Settings) {
		s.Archived, s.Done = moved(s.Archived, from, to), moved(s.Done, from, to)
		if s.Current != nil && *s.Current == from {
			s.Current = &to
		}
	})
	b.mu.Lock()
	if b.focus != nil && *b.focus == from {
		b.focus = &to
	}
	if b.voice != nil && b.voice.to != nil && *b.voice.to == from {
		b.voice.to = &to
	}
	b.mu.Unlock()
	b.emit(EventAgents, b.agents(context.Background()))
	b.browser.Renamed(paneKey(from), paneKey(to))
	b.emit(EventRenamed, Renamed{from, to})
	if err == nil && s.Current != nil {
		b.emit(EventCurrent, *s.Current)
	}
}

func moved(all map[string]int64, from, to PaneRef) map[string]int64 {
	out := map[string]int64{}
	for k, at := range all {
		if k == from.key() {
			k = to.key()
		}
		out[k] = at
	}
	return out
}
