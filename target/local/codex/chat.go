package codex

import (
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

const (
	turns    = 40  // read of a conversation, the last ones
	mostSaid = 400 // messages shown
)

// item is a piece of a conversation: something said, or a tool used.
type item struct {
	Type, ID, Text string
	Content        json.RawMessage // of the user's message
	Command        string
	Status         string
	Printed        string `json:"aggregatedOutput"`
	Changes        []struct{ Path string }
	Server, Tool   string
	Namespace      string
	Query, Path    string
	Prompt         string
	StartedAtMs    int64
	CompletedAtMs  int64
}

type turnOf struct {
	ID          string
	Status      string
	Items       []item
	Error       *struct{ Message string }
	StartedAt   int64 // s
	CompletedAt int64
	DurationMs  int64
}

// Chat is what was said lately in one session. It is read each time, and kept nowhere.
func (c *client) Chat(ctx context.Context, name string) (session.Chat, error) {
	chat := session.Chat{Available: true, Messages: []session.Message{}}
	r, err := c.c.find(ctx, name)
	if err != nil {
		return session.Chat{}, err
	}
	var got struct{ Data []turnOf }
	err = c.c.ask(ctx, "thread/turns/list", map[string]any{"threadId": r.id, "limit": turns, "sortDirection": "desc", "itemsView": "full", "deferImages": true}, &got)
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	var news []item
	l := c.c.live[r.id]
	if l != nil {
		news = l.items
		for _, t := range l.later {
			chat.Sent = append(chat.Sent, session.Sent{Text: t, Later: true})
		}
	}
	if err != nil && len(news) == 0 {
		if l.atWork() {
			return chat, nil // it isn't filed yet
		}
		return chat, err
	}
	var last []item
	for i := len(got.Data) - 1; i >= 0; i-- {
		t := got.Data[i]
		if i == 0 && l != nil {
			t.Items = merged(t.Items, news)
			news = nil
		}
		chat.Messages = append(chat.Messages, t.messages()...)
		last = t.Items
	}
	if len(news) > 0 {
		chat.Messages = append(chat.Messages, (&turnOf{Items: news}).messages()...)
		last = news
	}
	chat.Messages = chat.Messages[max(0, len(chat.Messages)-mostSaid):]
	for _, i := range last {
		if i.Type == "commandExecution" && i.Printed != "" {
			p := []rune(strings.TrimSpace(i.Printed))
			chat.Printed = string(p[max(0, len(p)-1500):])
		}
	}
	if l.atWork() {
		chat.Plan = l.plan
		var used string
		for _, i := range last {
			if t := i.used(); t != "" {
				if used = t; i.Status == "inProgress" {
					chat.Steps = append(chat.Steps, t)
				}
			} else if i.Type == "agentMessage" {
				used = ""
			}
		}
		if len(chat.Steps) == 0 && used != "" {
			chat.Steps = []string{used}
		}
	}
	return chat, nil
}

// merged has what came by itself in the place of what was filed, which can be behind. News of an earlier turn than the last
// filed one are filed already; of a later one they come after it.
func merged(filed, news []item) []item {
	at := map[string]int{}
	out := append([]item{}, filed...)
	for i, x := range out {
		at[x.ID] = i
	}
	for _, x := range news {
		if i, ok := at[x.ID]; !ok {
			out = append(out, x)
		} else if len(x.Text) >= len(out[i].Text) {
			if x.Content == nil {
				x.Content = out[i].Content
			}
			out[i] = x
		}
	}
	return out
}

func (t *turnOf) messages() (out []session.Message) {
	answer := -1
	for _, i := range t.Items {
		m := session.Message{ID: i.ID, At: clock(max(i.CompletedAtMs, i.StartedAtMs), t.StartedAt)}
		switch i.Type {
		case "userMessage":
			m.Role, m.Text = session.RoleYou, i.words()
		case "agentMessage", "plan":
			m.Role, m.Text = session.RoleAgent, strings.TrimSpace(i.Text)
		case "contextCompaction":
			m.Role, m.Text = session.RoleNote, "Earlier parts of this conversation were summed up, to make room."
		default:
			m.Role, m.Text = session.RoleTool, i.used()
		}
		if m.Text == "" {
			continue
		}
		if m.Role == session.RoleAgent {
			answer = len(out)
		}
		out = append(out, m)
	}
	if answer >= 0 && t.Status == "completed" {
		out[answer].Took = t.DurationMs
		if t.CompletedAt > 0 {
			out[answer].At = clock(0, t.CompletedAt)
		}
	}
	if t.Error != nil && t.Error.Message != "" {
		out = append(out, session.Message{ID: t.ID + "-error", Role: session.RoleNote, Text: "It stopped: " + t.Error.Message, At: clock(0, t.CompletedAt)})
	}
	return out
}

func clock(ms, s int64) string {
	switch {
	case ms > 0:
		return time.UnixMilli(ms).UTC().Format(time.RFC3339)
	case s > 0:
		return time.Unix(s, 0).UTC().Format(time.RFC3339)
	}
	return ""
}

// words are the user's, without the pictures that aren't named in them.
func (i item) words() string {
	var parts []struct{ Type, Text string }
	_ = json.Unmarshal(i.Content, &parts)
	var said []string
	named, seen := false, false
	for _, p := range parts {
		switch p.Type {
		case "text":
			said = append(said, p.Text)
			named = named || strings.Contains(p.Text, "[picture, open it to see it: ")
		case "image", "localImage":
			seen = true
		}
	}
	if seen && !named {
		said = append(said, "(a picture)")
	}
	return strings.TrimSpace(strings.Join(said, "\n"))
}

var shell = regexp.MustCompile(`(?s)^/bin/(?:zsh|bash|sh) -l?c '([^']*)'$`)

// used says in one line what tool it was, "" for what isn't one.
func (i item) used() string {
	line := func(name, what string) string {
		r := []rune(strings.Join(strings.Fields(what), " "))
		if len(r) > 300 {
			r = append(r[:300], '…')
		}
		return name + ": " + string(r)
	}
	switch i.Type {
	case "commandExecution":
		cmd := i.Command
		if m := shell.FindStringSubmatch(cmd); m != nil {
			cmd = m[1]
		}
		return line("Bash", cmd)
	case "fileChange":
		return line("Edit", i.files())
	case "mcpToolCall":
		return line(i.Server, i.Tool)
	case "dynamicToolCall":
		return line(i.Tool, i.Namespace)
	case "webSearch":
		return line("WebSearch", i.Query)
	case "imageView":
		return line("Read", i.Path)
	case "collabAgentToolCall":
		return line("Agent", i.Prompt)
	}
	return ""
}

func (i item) files() string {
	var out []string
	for _, c := range i.Changes {
		out = append(out, filepath.Clean(c.Path))
	}
	return strings.Join(out, ", ")
}
