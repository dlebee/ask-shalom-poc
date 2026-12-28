package backend

import (
	"context"
	"time"

	"github.com/dlebee/ask-shalom-poc/files"
	"github.com/dlebee/ask-shalom-poc/session"
)

// Conversation is one session as a chat: what was said, what it's doing and what it asks.
type Conversation struct {
	Model     string            `json:"model,omitempty"` // in use, as the program names it
	Context   *session.Context  `json:"context,omitempty"`
	Available bool              `json:"available"` // false: only its terminal can be shown
	Messages  []session.Message `json:"messages"`
	State     string            `json:"state"`
	Ask       string            `json:"ask,omitempty"`
	Error     string            `json:"error,omitempty"`
	// Files are the ones the session made or names (files.Find).
	Files []files.File `json:"files"`
	// Note is the status line the agent wrote on its pane; Progress its percent.
	Note     string `json:"note,omitempty"`
	Progress *int   `json:"progress,omitempty"`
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
			out.State, out.Ask, out.Context, out.Model = s.State, s.Ask, s.Context, s.Model
			out.Note, out.Progress, out.Page = s.Note, s.Progress, s.Page
		}
	}
	c, err := sc.Chat(ctx, p.Session)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.Available = c.Available
	if c.Messages != nil {
		out.Messages = c.Messages
		out.Files = append(out.Files, files.Find(c.Messages)...)
	}
	return out
}
