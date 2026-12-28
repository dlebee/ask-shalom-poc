package backend

import (
	"context"
	"strings"
	"sync"
	"time"
)

// previewLines is how much of each session's screen the agent overview shows.
const previewLines = 10

// SessionCard is one session in the agent overview: what it's doing and the end of its screen.
type SessionCard struct {
	Name    string   `json:"name"`
	State   string   `json:"state"`
	Title   string   `json:"title,omitempty"`
	Ask     string   `json:"ask,omitempty"`
	Started string   `json:"started,omitempty"` // RFC 3339
	Lines   []string `json:"lines"`
	Error   string   `json:"error,omitempty"`
}

type AgentOverview struct {
	Sessions []SessionCard `json:"sessions"`
	Error    string        `json:"error,omitempty"`
}

// Overview reads every session of one agent live, over one connection. p.Session is ignored.
func (b *Backend) Overview(p PaneRef) AgentOverview {
	out := AgentOverview{Sessions: []SessionCard{}}
	sc, err := b.sessions(p)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	defer sc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	list, err := sc.List(ctx)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.Sessions = make([]SessionCard, len(list))
	var wg sync.WaitGroup
	for i, s := range list {
		c := &out.Sessions[i]
		*c = SessionCard{Name: s.Name, State: s.State, Title: s.Title, Ask: s.Ask, Lines: []string{}}
		if !s.Started.IsZero() {
			c.Started = s.Started.Format(time.RFC3339)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			o, err := sc.Output(ctx, c.Name, 60)
			if err != nil {
				c.Error = err.Error()
				return
			}
			c.Lines = tail(o.Lines, previewLines)
		}()
	}
	wg.Wait()
	return out
}

// tail returns the last n lines that aren't blank.
func tail(lines []string, n int) []string {
	out := make([]string, 0, n)
	for _, l := range lines {
		if l = strings.TrimRight(l, " \t\r"); l != "" {
			out = append(out, l)
		}
	}
	return out[max(0, len(out)-n):]
}

// AnswerSession approves or declines what a session asks, from the agent overview. An open card for
// it in Shalom's chat is marked answered too.
func (b *Backend) AnswerSession(p PaneRef, approve bool) error {
	b.mu.Lock()
	id := ""
	for _, e := range b.chat {
		if a := e.Ask; a != nil && a.Answered == "" && a.Target == p.Target && a.Namespace == p.Namespace && a.Agent == p.Agent && a.Session == p.Session {
			id = e.ID
		}
	}
	b.mu.Unlock()
	if id != "" {
		_, err := b.Answer(id, approve)
		return err
	}
	sc, err := b.sessions(p)
	if err != nil {
		return err
	}
	defer sc.Close()
	err = sc.Answer(context.Background(), p.Session, approve)
	go b.refresh(context.Background())
	return err
}
