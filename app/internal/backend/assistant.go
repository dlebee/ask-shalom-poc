package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
)

// The assistant is Shalom inside the app: a tool loop over shalom.Model with the same tools the
// MCP server offers. It stays here until the shalom package ships its own router; then this file
// becomes a thin call into it.

// ChatEntry is one line of the conversation as the UI shows it.
type ChatEntry struct {
	ID    string   `json:"id"`
	Role  string   `json:"role"` // you, shalom
	Text  string   `json:"text"`
	Route *Route   `json:"route,omitempty"`
	Ask   *AskView `json:"ask,omitempty"`
	Time  string   `json:"time"`
}

// Route is the "→ agent · session" tag: where Shalom sent something, or where it came from.
type Route struct {
	Dir       string `json:"dir"` // to, from
	Target    string `json:"target"`
	Namespace string `json:"namespace"`
	Agent     string `json:"agent"`
	Session   string `json:"session"`
}

type AskView struct {
	Route
	Question string `json:"question"`
	Answered string `json:"answered,omitempty"` // approved, declined
}

// PaneRef names the session shown in the live pane.
type PaneRef struct {
	Target    string `json:"target"`
	Namespace string `json:"namespace"`
	Agent     string `json:"agent"`
	Session   string `json:"session"`
}

const systemPrompt = `You are Shalom. You never do the work yourself: you route what the user says to the right agent session with your tools, and say briefly what came back.`

var tools = []shalom.Tool{
	tool("list_agents", "every agent, every target, with their sessions", nil),
	tool("list_sessions", "an agent's sessions", props{"agent": "agent name"}),
	tool("session_status", "running, done, needs you", props{"agent": "agent name", "session": "session name"}),
	tool("read_panes", "what a session shows", props{"agent": "agent name", "session": "session name"}),
	tool("send_to_session", "your words, to one session", props{"agent": "agent name", "session": "session name", "text": "what to send"}),
	tool("start_session", "a new session on an agent", props{"agent": "agent name", "session": "new session name", "prompt": "first prompt"}),
	tool("show_pane", "bring a pane into focus", props{"agent": "agent name", "session": "session name"}),
	tool("answer", "approve or decline", props{"agent": "agent name", "session": "session name", "approve": "true or false"}),
}

type props map[string]string

func tool(name, desc string, p props) shalom.Tool {
	schema := map[string]any{"type": "object", "properties": map[string]any{}}
	for k, d := range p {
		schema["properties"].(map[string]any)[k] = map[string]any{"type": "string", "description": d}
	}
	return shalom.Tool{Name: name, Description: desc, Parameters: schema}
}

// turnResult collects what a turn's tool calls did, for the chat entry and the live pane.
type turnResult struct {
	route *Route
	ask   *AskView
	focus *PaneRef
}

func (b *Backend) runTurn(ctx context.Context, text string) (ChatEntry, error) {
	if err := b.w.Memory.Append(shalom.Message{Role: "user", Content: text}); err != nil {
		return ChatEntry{}, err
	}
	recent, err := b.w.Memory.Recent(ctx)
	if err != nil {
		return ChatEntry{}, err
	}
	msgs := append([]shalom.Message{{Role: "system", Content: systemPrompt}}, recent...)
	var res turnResult
	for range 8 {
		reply, err := b.w.Model.Chat(ctx, msgs, tools)
		if err != nil {
			return ChatEntry{}, err
		}
		msgs = append(msgs, reply)
		if len(reply.ToolCalls) == 0 {
			_ = b.w.Memory.Append(shalom.Message{Role: "assistant", Content: reply.Content})
			return b.entry("shalom", reply.Content, res.route, res.ask), b.applyFocus(res.focus)
		}
		for _, call := range reply.ToolCalls {
			out := b.runTool(ctx, call, &res)
			msgs = append(msgs, shalom.Message{Role: "tool", ToolCallID: call.ID, Content: out})
		}
	}
	return b.entry("shalom", "I went round in circles on that one. Say it another way?", nil, nil), nil
}

func (b *Backend) applyFocus(p *PaneRef) error {
	if p != nil {
		b.setFocus(*p)
	}
	return nil
}

func arg(c shalom.ToolCall, k string) string {
	v, _ := c.Arguments[k]
	switch v := v.(type) {
	case string:
		return v
	case bool:
		return fmt.Sprint(v)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

func jsonOut(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func errOut(err error) string { return jsonOut(map[string]string{"error": err.Error()}) }

func (b *Backend) runTool(ctx context.Context, c shalom.ToolCall, res *turnResult) string {
	refs := b.st.get().Targets
	if c.Name == "list_agents" {
		return jsonOut(b.fl.agents(ctx, refs))
	}
	a, t, err := b.fl.find(ctx, refs, arg(c, "agent"))
	if err != nil {
		return errOut(err)
	}
	if c.Name == "list_sessions" {
		return jsonOut(a.Sessions)
	}
	sc, err := t.Sessions(ctx, refOf(a))
	if err != nil {
		return errOut(err)
	}
	defer sc.Close()
	name := arg(c, "session")
	if name == "" && len(a.Sessions) > 0 {
		name = pickSession(a.Sessions)
	}
	route := &Route{Dir: "to", Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: name}
	pane := &PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: name}
	switch c.Name {
	case "session_status":
		for _, s := range a.Sessions {
			if s.Name == name {
				if s.State == "needs-you" {
					r := *route
					r.Dir = "from"
					res.route = &r
					res.ask = &AskView{Route: r, Question: s.Ask}
					res.focus = pane
				}
				return jsonOut(s)
			}
		}
		return errOut(fmt.Errorf("no session %q on %s", name, a.Name))
	case "read_panes":
		out, err := sc.Output(ctx, name, 40)
		if err != nil {
			return errOut(err)
		}
		return jsonOut(out)
	case "send_to_session":
		if err := sc.Send(ctx, name, arg(c, "text")); err != nil {
			return errOut(err)
		}
		res.route, res.focus = route, pane
		return jsonOut(map[string]string{"sent": name})
	case "start_session":
		s, err := sc.Start(ctx, session.StartRequest{Name: name, Prompt: arg(c, "prompt")})
		if err != nil {
			return errOut(err)
		}
		route.Session, pane.Session = s.Name, s.Name
		res.route, res.focus = route, pane
		return jsonOut(s)
	case "show_pane":
		res.focus = pane
		r := *route
		r.Dir = "from"
		res.route = &r
		return jsonOut(map[string]string{"shown": name})
	case "answer":
		if err := sc.Answer(ctx, name, arg(c, "approve") == "true"); err != nil {
			return errOut(err)
		}
		res.route, res.focus = route, pane
		return jsonOut(map[string]string{"answered": name})
	}
	return errOut(fmt.Errorf("unknown tool %s", c.Name))
}

// pickSession prefers the session that needs you, then one that is running, then the first.
func pickSession(ss []SessionView) string {
	for _, want := range []string{"needs-you", "running"} {
		for _, s := range ss {
			if s.State == want {
				return s.Name
			}
		}
	}
	return ss[0].Name
}

func (b *Backend) entry(role, text string, r *Route, a *AskView) ChatEntry {
	b.mu.Lock()
	b.seq++
	e := ChatEntry{ID: fmt.Sprintf("m%d", b.seq), Role: role, Text: text, Route: r, Ask: a, Time: time.Now().Format(time.RFC3339)}
	b.chat = append(b.chat, e)
	b.mu.Unlock()
	return e
}
