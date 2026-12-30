package backend

import (
	"context"
	"time"

	"github.com/dlebee/ask-shalom-poc/files"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom/background"
)

// Conversation is one session as a chat: what was said, what it's doing and what it asks.
type Conversation struct {
	Model     string            `json:"model,omitempty"` // in use, as the program names it
	Context   *session.Context  `json:"context,omitempty"`
	Available bool              `json:"available"` // false: only its terminal can be shown
	Messages  []session.Message `json:"messages"`
	Steps     []string          `json:"steps,omitempty"` // session.Chat
	Sent      []session.Sent    `json:"sent,omitempty"`  // on their way, also those said on a call
	State     string            `json:"state"`
	Ask       string            `json:"ask,omitempty"`
	AskThere  bool              `json:"askThere,omitempty"` // only its program can take the answer (OpenThere)
	Error     string            `json:"error,omitempty"`
	// Files are the ones the session made or names (files.Find).
	Files []files.File `json:"files"`
	// Note is the status line the agent wrote on its pane; Progress its percent.
	Note     string         `json:"note,omitempty"`
	Progress *int           `json:"progress,omitempty"`
	Count    *session.Count `json:"count,omitempty"` // the same, when it gave a count
	// Page is the HTML file it shows there, live.
	Page *session.Page `json:"page,omitempty"`
}

func (b *Backend) Conversation(p PaneRef) Conversation {
	out := Conversation{Messages: []session.Message{}, Files: []files.File{}}
	sc, err := b.sessions(p)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	defer sc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	// The state first: read after the chat, "done" could come with its last words still missing.
	ss, err := sc.List(ctx)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	for _, s := range ss {
		if s.Name == p.Session {
			out.State, out.Ask, out.AskThere, out.Context, out.Model = s.State, s.Ask, s.AskThere, s.Context, s.Model
			out.Note, out.Progress, out.Count, out.Page = s.Note, s.Progress, s.Count, s.Page
		}
	}
	c, err := sc.Chat(ctx, p.Session)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.Available, out.Sent, out.Steps = c.Available, c.Sent, c.Steps
	if c.Messages != nil {
		out.Messages = c.Messages
		out.Files = append(out.Files, files.Find(c.Messages)...)
	}
	return out
}

// Suggest says where a session stands and what you could answer, once it has stopped. Nothing is sent by it.
// Without a model on this machine, or while the session works or asks for a permission, there is nothing.
func (b *Backend) Suggest(p PaneRef) (session.Suggestion, error) {
	var none session.Suggestion
	m, err := b.background(background.Replies)
	if m == nil {
		return none, err
	}
	c := b.Conversation(p)
	if c.Error != "" || atWork(c.State) || len(c.Messages) == 0 {
		return none, nil
	}
	last := c.Messages[len(c.Messages)-1]
	key := p.key() + "\n" + last.ID + "\n" + last.Text
	b.mu.Lock()
	had := b.suggested
	b.mu.Unlock()
	if had.key == key {
		return had.s, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := background.Suggest(ctx, m, c.Messages)
	if err != nil {
		return none, err
	}
	b.mu.Lock()
	b.suggested = suggested{key, s}
	b.mu.Unlock()
	return s, nil
}

type suggested struct {
	key string // the session and its last words
	s   session.Suggestion
}
