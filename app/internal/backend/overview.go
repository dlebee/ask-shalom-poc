package backend

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
)

// previewLines is how much of each session's screen the agent overview shows.
const previewLines = 10

// SessionCard is one session in the agent overview: what it's doing and the end of its screen.
type SessionCard struct {
	Context *session.Context `json:"context,omitempty"`
	Model   string           `json:"model,omitempty"`
	Name    string           `json:"name"`
	// Workspace is the folder it works in, by its name there.
	Workspace string   `json:"workspace,omitempty"`
	State     string   `json:"state"`
	Title     string   `json:"title,omitempty"`
	Ask       string   `json:"ask,omitempty"`
	AskThere  bool     `json:"askThere,omitempty"`
	Waiting   string   `json:"waiting,omitempty"` // as in SessionView
	Owner     string   `json:"owner,omitempty"`   // as in SessionView
	Started   string   `json:"started,omitempty"` // RFC 3339
	Said      string   `json:"said,omitempty"`    // the agent's last words
	Lines     []string `json:"lines"`             // else the end of its screen
	Error     string   `json:"error,omitempty"`
	// Note is the status line the agent wrote on its pane; Progress its percent.
	Note     string `json:"note,omitempty"`
	Progress *int   `json:"progress,omitempty"`
}

type AgentOverview struct {
	Sessions []SessionCard `json:"sessions"`
	Error    string        `json:"error,omitempty"`
}

// Overview reads every session of one agent live, over one connection. p.Session is ignored. Of a computer it
// shows only the list: what is said there is read one session at a time, when it is opened.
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
	ref, _ := b.ref(p.Target)
	out.Sessions = make([]SessionCard, len(list))
	var wg sync.WaitGroup
	for i, s := range list {
		c := &out.Sessions[i]
		*c = SessionCard{Name: s.Name, Workspace: s.Workspace, State: s.State, Title: s.Title, Ask: s.Ask, AskThere: s.AskThere, Waiting: s.Waiting, Owner: s.Owner, Context: s.Context, Model: s.Model, Note: s.Note, Progress: s.Progress, Lines: []string{}}
		if !s.Started.IsZero() {
			c.Started = s.Started.Format(time.RFC3339)
		}
		if isComputer(ref) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if said := lastSaid(ctx, sc, c.Name); said != "" {
				c.Said = said
				return
			}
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

// lastSaid is the last thing the agent said in a session, if its program keeps the conversation.
func lastSaid(ctx context.Context, sc target.SessionClient, name string) string {
	c, err := sc.Chat(ctx, name)
	if err != nil || !c.Available {
		return ""
	}
	for i := len(c.Messages) - 1; i >= 0; i-- {
		if m := c.Messages[i]; m.Role == "agent" {
			return m.Text
		}
	}
	return "Nothing said yet."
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

// Handled takes a session off those that wait for the user: what it needed was done somewhere else.
func (b *Backend) Handled(p PaneRef) error {
	sc, err := b.sessions(p)
	if err != nil {
		return err
	}
	defer sc.Close()
	h, ok := sc.(target.Handler)
	if !ok {
		return errors.New("sessions there can't be marked as done")
	}
	return h.Handled(context.Background(), p.Session)
}

// Allow lets through, from now on and in all of its project, what a session's program stopped by itself (the
// message is the one that shows it): only that, or any like it. Then the session is told to try again. It is for
// the user's own press: nothing Shalom can call leads here.
func (b *Backend) Allow(p PaneRef, message string, alike bool) error {
	sc, err := b.sessions(p)
	if err != nil {
		return err
	}
	defer sc.Close()
	a, ok := sc.(target.Allower)
	if !ok {
		return errors.New("sessions there have no rules to add to")
	}
	rules, err := a.Allow(context.Background(), p.Session, message, alike)
	if err != nil {
		return err
	}
	said := "I pressed Allow in Ask Shalom, so this project's Claude settings now have the rule " + strings.Join(rules, ", ") +
		". If it's still needed, try again what auto mode stopped."
	if err := b.SendDirect(p, said); err != nil {
		return fmt.Errorf("the rule is added, but the session couldn't be told: %w", err)
	}
	return nil
}

// OpenThere shows a session in its own program.
func (b *Backend) OpenThere(p PaneRef) error {
	sc, err := b.sessions(p)
	if err != nil {
		return err
	}
	defer sc.Close()
	o, ok := sc.(target.Window)
	if !ok {
		return errors.New("that session has no program on this computer")
	}
	return o.Open(context.Background(), p.Session)
}

// TakeOver gets a session from its own program, once the user has said yes there.
func (b *Backend) TakeOver(p PaneRef) error {
	return b.handover(p, target.Handover.TakeOver)
}

// GiveBack returns it.
func (b *Backend) GiveBack(p PaneRef) error {
	return b.handover(p, target.Handover.GiveBack)
}

func (b *Backend) handover(p PaneRef, do func(target.Handover, context.Context, string) error) error {
	sc, err := b.sessions(p)
	if err != nil {
		return err
	}
	defer sc.Close()
	h, ok := sc.(target.Handover)
	if !ok {
		return errors.New("that session is Ask Shalom's already")
	}
	if err := do(h, context.Background(), p.Session); err != nil {
		return err
	}
	b.emit(EventAgents, b.agents(context.Background()))
	return nil
}

// AnswerSession approves or declines what a session asks, from the agent overview. An open card for
// it in Shalom's chat is marked answered too.
func (b *Backend) AnswerSession(p PaneRef, approve bool) error {
	b.takenUp(p)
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
