package backend

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/door"
	"github.com/dlebee/ask-shalom-poc/target"
)

// Terminals that sessions of this computer opened inside the app (package door), in place of windows of their own.

// Terminal is one of them.
type Terminal struct {
	ID      string `json:"id"` // for RunRead and the others
	Session string `json:"session"`
	Command string `json:"command"`
}

// openDoor answers sessions from now on.
func (b *Backend) openDoor(dir string) {
	program, err := os.Executable()
	var c io.Closer
	if err == nil {
		c, err = door.Open(dir, program, func(a door.Ask, say func(door.Said) error) { b.runFor(a, say) })
	}
	if err != nil {
		log.Printf("no terminals for sessions: %v", err)
		return
	}
	b.mu.Lock()
	b.door = c
	b.mu.Unlock()
}

// paneOf passes on what a session of this computer wrote on its pane.
func (b *Backend) paneOf(a door.Ask) error {
	for _, ref := range b.st.get().Targets {
		if !isComputer(ref) {
			continue
		}
		t, err := b.fl.get(context.Background(), ref)
		if err != nil {
			return err
		}
		agents, err := t.ListAgents(context.Background(), "")
		if err != nil || len(agents) == 0 {
			return errors.New("the app can't see the sessions of this Mac now")
		}
		sc, err := t.Sessions(context.Background(), target.AgentRef{Namespace: agents[0].Metadata.Namespace, Name: agents[0].Metadata.Name})
		if err != nil {
			return err
		}
		defer sc.Close()
		p, ok := sc.(target.Paner)
		if !ok {
			return errors.New("there are no panes for this session")
		}
		if err := p.SetPane(context.Background(), a.ID, *a.Pane); err != nil {
			return err
		}
		b.emit(EventAgents, b.agents(context.Background()))
		return nil
	}
	return errors.New("the app doesn't show the sessions of this Mac. The user can add it in Settings, Targets")
}

// forkOf starts a fork of a session of this computer.
func (b *Backend) forkOf(a door.Ask) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, ref := range b.st.get().Targets {
		if !isComputer(ref) {
			continue
		}
		t, err := b.fl.get(ctx, ref)
		if err != nil {
			return "", err
		}
		agents, err := t.ListAgents(ctx, "")
		if err != nil {
			return "", err
		}
		for _, x := range agents {
			sc, err := t.Sessions(ctx, target.AgentRef{Namespace: x.Metadata.Namespace, Name: x.Metadata.Name})
			if err != nil {
				continue
			}
			f, ok := sc.(target.Forker)
			if !ok {
				_ = sc.Close()
				continue
			}
			defer sc.Close()
			name, err := f.Fork(ctx, a.ID, a.Fork.Name, a.Fork.Task)
			if err == nil {
				b.emit(EventAgents, b.agents(ctx))
			}
			return name, err
		}
	}
	return "", errors.New("the app doesn't show the Claude sessions of this Mac. The user can add them in Settings, Targets")
}

func (b *Backend) runFor(a door.Ask, say func(door.Said) error) {
	if a.Other != nil {
		b.othersFor(a, say)
		return
	}
	if a.Fork != nil {
		name, err := b.forkOf(a)
		s := door.Said{Over: true, Output: []byte(name)}
		if err != nil {
			s.Error = err.Error()
		}
		_ = say(s)
		return
	}
	if a.Pane != nil {
		s := door.Said{Over: true}
		if err := b.paneOf(a); err != nil {
			s.Error = err.Error()
		}
		_ = say(s)
		return
	}
	if b.w.Front != nil {
		b.w.Front() // before the command: 1Password asks at once only for the app in front
		time.Sleep(400 * time.Millisecond)
	}
	id, err := b.runs.Start(a.Dir, a.Command, 88, 6)
	if err != nil {
		_ = say(door.Said{Error: err.Error()})
		return
	}
	if a.Session == "" {
		a.Session = "A session"
	}
	b.mu.Lock()
	b.terminals = append(b.terminals, Terminal{ID: id, Session: a.Session, Command: a.Command})
	b.mu.Unlock()
	b.emit(EventTerminals, b.Terminals())
	for at := int64(0); ; {
		c, err := b.runs.Read(context.Background(), id, at)
		if err != nil {
			_ = say(door.Said{Error: err.Error()})
			return
		}
		at = c.At
		if err := say(door.Said{Output: c.Data, Over: c.Over, Code: c.Code}); err != nil || c.Over {
			return // a session that doesn't listen anymore leaves its terminal to the user
		}
	}
}

func (b *Backend) Terminals() []Terminal {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Terminal{}, b.terminals...)
}

// CloseTerminal puts one away, and stops what still runs in it.
func (b *Backend) CloseTerminal(id string) {
	_ = b.runs.Stop(id)
	b.mu.Lock()
	b.terminals = slices.DeleteFunc(b.terminals, func(t Terminal) bool { return strings.EqualFold(t.ID, id) })
	b.mu.Unlock()
	b.emit(EventTerminals, b.Terminals())
}
