package acp

import "encoding/json"

type Kind string

const (
	User     Kind = "user" // what the owner said, when it is read back
	Said     Kind = "said" // a piece of the answer
	Thought  Kind = "thought"
	ToolUse  Kind = "tool" // a tool is used, or what is new about one: the same Tool.ID, and only what changed
	Plan     Kind = "plan" // all its steps, or with Merge those that changed
	Titled   Kind = "title"
	Settled  Kind = "settings" // all settings, as they are now
	ModeKind Kind = "mode"
)

// Update is one thing that happened in a conversation. Only what belongs to its Kind is set.
type Update struct {
	Session  string
	Kind     Kind
	Past     bool   // read back by Load
	Text     string // of User, Said, Thought; the title; the mode's ID
	Tool     Tool
	Steps    []Step
	Merge    bool
	Settings Settings
}

type Tool struct {
	ID     string // as it is: Cursor's have a line break in them
	Title  string
	Kind   string // read, edit, execute, ...
	Status string // pending, in_progress, completed, failed
	Text   string // what it said, or why it asks
	Input  json.RawMessage
	Output json.RawMessage
}

type Step struct {
	ID     string `json:"id"`
	Text   string `json:"content"`
	Status string `json:"status"` // pending, in_progress, completed
}

// Ask is the program wanting to use a tool.
type Ask struct {
	Session string
	Tool    Tool
	Options []Option
}

type Option struct {
	ID   string `json:"optionId"`
	Name string `json:"name"`
	Kind string `json:"kind"` // allow_once, allow_always, reject_once, reject_always
}

type rawTool struct {
	ToolCallID, Title, Kind, Status string
	RawInput, RawOutput             json.RawMessage
	Content                         []struct{ Content struct{ Text string } }
}

func (r rawTool) tool() Tool {
	t := Tool{ID: r.ToolCallID, Title: r.Title, Kind: r.Kind, Status: r.Status, Input: r.RawInput, Output: r.RawOutput}
	for _, c := range r.Content {
		if c.Content.Text != "" && t.Text != "" {
			t.Text += "\n"
		}
		t.Text += c.Content.Text
	}
	return t
}

func readUpdate(b []byte) (Update, bool) {
	var p struct {
		SessionID string          `json:"sessionId"`
		Update    json.RawMessage `json:"update"`
	}
	var k struct {
		Kind string `json:"sessionUpdate"`
	}
	if json.Unmarshal(b, &p) != nil || json.Unmarshal(p.Update, &k) != nil {
		return Update{}, false
	}
	u := Update{Session: p.SessionID}
	into := func(v any) bool { return json.Unmarshal(p.Update, v) == nil }
	switch k.Kind {
	case "user_message_chunk", "agent_message_chunk", "agent_thought_chunk":
		u.Kind = map[string]Kind{"user_message_chunk": User, "agent_message_chunk": Said, "agent_thought_chunk": Thought}[k.Kind]
		var v struct{ Content struct{ Text string } }
		ok := into(&v)
		u.Text = v.Content.Text
		return u, ok && u.Text != ""
	case "tool_call", "tool_call_update":
		var v rawTool
		ok := into(&v)
		u.Kind, u.Tool = ToolUse, v.tool()
		return u, ok && u.Tool.ID != ""
	case "plan":
		var v struct{ Entries []Step }
		ok := into(&v)
		u.Kind, u.Steps = Plan, v.Entries
		return u, ok
	case "session_info_update":
		var v struct{ Title string }
		ok := into(&v)
		u.Kind, u.Text = Titled, v.Title
		return u, ok && v.Title != ""
	case "config_option_update":
		var v struct {
			ConfigOptions Settings `json:"configOptions"`
		}
		ok := into(&v)
		u.Kind, u.Settings = Settled, v.ConfigOptions
		return u, ok
	case "current_mode_update":
		var v struct{ CurrentModeID string }
		ok := into(&v)
		u.Kind, u.Text = ModeKind, v.CurrentModeID
		return u, ok
	}
	return u, false // the commands it has, and what is new to us
}

func cursorPlan(b []byte) (Update, bool) {
	var v struct {
		SessionID string
		Todos     []Step
		Merge     bool
	}
	err := json.Unmarshal(b, &v)
	return Update{Session: v.SessionID, Kind: Plan, Steps: v.Todos, Merge: v.Merge}, err == nil
}
