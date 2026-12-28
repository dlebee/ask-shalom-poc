// Package shalom is the assistant you talk to. It never does the work: it only routes to agents
// through the same tools the MCP server offers, and relays what comes back.
package shalom

import "context"

// Capabilities decide how voice is wired: an audio model gets the microphone streamed straight
// in; a text model gets a transcript and its replies are spoken by a local voice.
type Capabilities struct {
	Audio         bool `json:"audio"`
	ToolCalls     bool `json:"toolCalls"`
	ContextTokens int  `json:"contextTokens"`
}

type Message struct {
	Role       string     `json:"role"` // system, user, assistant, tool
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"toolCalls,omitempty"`
	ToolCallID string     `json:"toolCallId,omitempty"`
	// Tokens is what the model had in its context for this answer, the answer included; 0: not told.
	Tokens int `json:"-"`
}

type ToolCall struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"` // JSON Schema
}

// Model is Shalom's brain, swappable: local (Ollama) or hosted (Claude, GPT).
type Model interface {
	Name() string
	Capabilities() Capabilities
	// Chat returns the next assistant message: text, tool calls, or both.
	Chat(ctx context.Context, msgs []Message, tools []Tool) (Message, error)
}

// Memory is Shalom's own conversation: light, per device, compacted when long. Agents' work is
// never copied here; Shalom fetches it from the agents when it needs it.
type Memory interface {
	Append(m Message) error
	Recent(ctx context.Context) ([]Message, error) // compacted as needed
}
