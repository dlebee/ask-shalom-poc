package codex

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/appserver"
	"github.com/dlebee/ask-shalom-poc/session"
)

// said takes in what the server says by itself.
func (c *codex) said(e appserver.Event) {
	var p struct {
		ThreadID  string
		TurnID    string
		ItemID    string
		RequestID json.RawMessage
		Delta     string
		Item      item
		Turn      struct {
			ID     string
			Status string
			Error  *struct{ Message string }
		}
		TokenUsage struct {
			Last               struct{ TotalTokens int }
			ModelContextWindow int
		}
		Plan     []struct{ Step, Status string }
		Settings struct {
			rights
			Box json.RawMessage `json:"sandboxPolicy"`
		} `json:"threadSettings"`
	}
	_ = json.Unmarshal(e.Params, &p)
	c.mu.Lock()
	defer c.mu.Unlock()
	if e.ID != nil {
		c.asked(e, p.ThreadID)
		return
	}
	switch e.Method {
	case appserver.Gone:
		c.srv = nil
		for _, l := range c.live {
			if l.atWork() {
				l.why = "Codex stopped while it was at work"
			}
			l.sending, l.turn, l.asks = false, "", nil
		}
		c.stale()
		return
	case "turn/started", "turn/completed", "turn/plan/updated", "item/started", "item/completed", "item/agentMessage/delta", "serverRequest/resolved", "thread/tokenUsage/updated", "thread/status/changed", "thread/closed", "thread/name/updated", "thread/settings/updated":
	default:
		return
	}
	if p.ThreadID == "" {
		return
	}
	switch e.Method {
	case "thread/status/changed", "thread/closed", "thread/name/updated":
		c.stale()
		return
	case "thread/settings/updated":
		p.Settings.Sandbox = p.Settings.Box
		c.has(p.ThreadID, p.Settings.rights)
		return
	case "thread/tokenUsage/updated":
		if u := p.TokenUsage; u.Last.TotalTokens > 0 {
			c.windows[p.ThreadID] = &session.Context{Used: u.Last.TotalTokens, Max: u.ModelContextWindow}
		}
		return
	}
	l := c.of(p.ThreadID)
	switch e.Method {
	case "turn/started":
		l.sending, l.turn, l.items, l.plan, l.why, l.answered = false, p.Turn.ID, nil, nil, "", time.Time{}
	case "turn/completed":
		l.sending, l.turn, l.asks = false, "", nil
		switch {
		case p.Turn.Error != nil:
			l.why = cmp.Or(strings.TrimSpace(p.Turn.Error.Message), "Codex couldn't go on")
		case p.Turn.Status == "completed":
			l.answered = time.Now()
		}
		go c.next(p.ThreadID, p.Turn.Error == nil)
	case "turn/plan/updated":
		l.plan = nil
		if len(p.Plan) > 0 {
			l.plan = &session.Plan{Total: len(p.Plan)}
			for _, s := range p.Plan {
				if s.Status == "completed" {
					l.plan.Done++
				} else if s.Status == "inProgress" && l.plan.Now == "" {
					l.plan.Now = s.Step
				}
			}
		}
		return
	case "item/started", "item/completed":
		if i := l.item(p.Item.ID); i >= 0 {
			l.items[i] = p.Item
		} else {
			l.items = append(l.items, p.Item)
		}
		return
	case "item/agentMessage/delta":
		if i := l.item(p.ItemID); i >= 0 {
			l.items[i].Text += p.Delta
		} else {
			l.items = append(l.items, item{Type: "agentMessage", ID: p.ItemID, Text: p.Delta})
		}
		return
	case "serverRequest/resolved":
		l.asks = slices.DeleteFunc(l.asks, func(a ask) bool { return string(a.id) == string(p.RequestID) })
	}
	c.stale()
}

func (l *live) item(id string) int {
	return slices.IndexFunc(l.items, func(i item) bool { return i.ID == id })
}

// asked keeps what Codex asks for the owner to answer. What can't be asked here is refused, so it doesn't wait forever. c.mu
// is held.
func (c *codex) asked(e appserver.Event, id string) {
	srv := c.srv
	refuse := func(why string) {
		if srv != nil {
			go func() { _ = srv.Refuse(e.ID, why) }()
		}
	}
	if id == "" {
		refuse("Ask Shalom doesn't know " + e.Method)
		return
	}
	l := c.of(id)
	var a ask
	switch e.Method {
	case "item/commandExecution/requestApproval":
		a = askCommand(e.Params)
	case "item/fileChange/requestApproval":
		a = askChange(e.Params, l.items)
	case "item/permissions/requestApproval":
		a = askPermissions(e.Params)
	case "item/tool/requestUserInput":
		refuse("The user can't answer this here. Ask it in plain words, at the end of your turn.")
		return
	default:
		refuse("Ask Shalom doesn't know " + e.Method)
		return
	}
	a.id = e.ID
	l.asks = append(l.asks, a)
	c.stale()
}

// next has a session that is done go on with what was left for then, or lets go of it. After a failure that waits for
// another turn.
func (c *codex) next(id string, good bool) {
	c.mu.Lock()
	l := c.live[id]
	c.mu.Unlock()
	if l == nil {
		return
	}
	l.op.Lock()
	c.mu.Lock()
	text := strings.Join(l.later, "\n\n")
	busy := l.atWork()
	c.mu.Unlock()
	if text != "" && good && !busy {
		err := (&client{c}).turn(context.Background(), id, l, text)
		c.mu.Lock()
		if err == nil {
			l.later = nil
		} else {
			l.why = err.Error()
		}
		c.mu.Unlock()
		if err == nil {
			l.op.Unlock()
			return
		}
	}
	l.op.Unlock()
	c.letGo(id)
}

// letGo leaves a session that is done, so that the ChatGPT app can go on with it: Codex frees it a minute later.
func (c *codex) letGo(id string) {
	c.mu.Lock()
	l, srv := c.live[id], c.srv
	c.mu.Unlock()
	if l == nil || srv == nil {
		return
	}
	l.op.Lock()
	defer l.op.Unlock()
	c.mu.Lock()
	busy := l.atWork()
	c.mu.Unlock()
	if !busy {
		_ = srv.Ask(context.Background(), "thread/unsubscribe", map[string]any{"threadId": id}, nil)
	}
}

func because(reason string) string {
	if reason = strings.Join(strings.Fields(reason), " "); reason == "" {
		return ""
	}
	return " It says: “" + reason + "”" // the model's words, so they are marked as that
}

func askCommand(params json.RawMessage) ask {
	var p struct {
		Kind, Reason, Command, CWD string
		Network                    *struct{ Host, Protocol string } `json:"networkApprovalContext"`
		More                       json.RawMessage                  `json:"additionalPermissions"`
		Can                        []json.RawMessage                `json:"availableDecisions"`
	}
	_ = json.Unmarshal(params, &p)
	text := "Run this command?"
	switch {
	case p.Network != nil:
		text = "Let it reach " + p.Network.Host + " (" + p.Network.Protocol + ")?"
	case p.Kind == "writeStdin":
		text = "Type this into the command that is running?"
	}
	if text += because(p.Reason); p.CWD != "" {
		text += " In " + p.CWD + "."
	}
	if len(p.More) > 0 && string(p.More) != "null" {
		text += " It would also be allowed this:" + session.Fence("json", string(p.More))
	}
	if p.Command != "" {
		text += session.Fence("sh", p.Command)
	}
	no := "decline" // it goes on without
	if len(p.Can) > 0 && !slices.ContainsFunc(p.Can, func(d json.RawMessage) bool { return string(d) == `"decline"` }) {
		no = "cancel" // it stops
	}
	return ask{text: text, yes: map[string]any{"decision": "accept"}, no: map[string]any{"decision": no}}
}

func askChange(params json.RawMessage, items []item) ask {
	var p struct{ ItemID, Reason, GrantRoot string }
	_ = json.Unmarshal(params, &p)
	text := "Change files?"
	if i := slices.IndexFunc(items, func(i item) bool { return i.ID == p.ItemID }); i >= 0 && len(items[i].Changes) > 0 {
		text = "Change " + items[i].files() + "?"
	}
	if text += because(p.Reason); p.GrantRoot != "" {
		text += " It could then write anywhere in " + p.GrantRoot + " until the session ends."
	}
	return ask{text: text, yes: map[string]any{"decision": "accept"}, no: map[string]any{"decision": "decline"}}
}

// askPermissions: a yes gives just what was asked, for this turn.
func askPermissions(params json.RawMessage) ask {
	var p struct {
		Reason      string
		Permissions map[string]json.RawMessage
	}
	_ = json.Unmarshal(params, &p)
	for k, v := range p.Permissions {
		if string(v) == "null" {
			delete(p.Permissions, k)
		}
	}
	if p.Permissions == nil {
		p.Permissions = map[string]json.RawMessage{}
	}
	b, _ := json.MarshalIndent(p.Permissions, "", "  ")
	return ask{text: "Allow it this, until it is done with what you asked?" + because(p.Reason) + session.Fence("json", string(b)),
		yes: map[string]any{"permissions": p.Permissions, "scope": "turn"}, no: map[string]any{"permissions": map[string]any{}, "scope": "turn"}}
}
