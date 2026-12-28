// Package ollama is a shalom.Model backed by a local Ollama server (default: Qwen, thinking off,
// kept warm). No API key, nothing leaves the machine.
package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

// DefaultModel won the routing test in E017 (20/20, median 1.76 s on an M3 Pro).
const DefaultModel = "qwen3.5:4b"

type Model struct {
	URL       string // default $OLLAMA_HOST or http://127.0.0.1:11434
	Tag       string // e.g. qwen3.5:4b
	KeepAlive string // how long Ollama keeps it loaded; default 30m
	HTTP      *http.Client
}

func New(tag string) *Model {
	if tag == "" {
		tag = DefaultModel
	}
	u := os.Getenv("OLLAMA_HOST")
	if u == "" {
		u = "http://127.0.0.1:11434"
	} else if !strings.HasPrefix(u, "http") {
		u = "http://" + u
	}
	return &Model{URL: strings.TrimRight(u, "/"), Tag: tag, KeepAlive: "30m", HTTP: http.DefaultClient}
}

func (m *Model) Name() string { return "ollama:" + m.Tag }

func (m *Model) Capabilities() shalom.Capabilities {
	// Qwen3.5 small models take text and images, not audio; tool calls are native.
	return shalom.Capabilities{Audio: false, ToolCalls: true, ContextTokens: 32768}
}

type msg struct {
	Role      string     `json:"role"`
	Content   string     `json:"content"`
	ToolCalls []toolCall `json:"tool_calls,omitempty"`
	ToolName  string     `json:"tool_name,omitempty"`
}

type toolCall struct {
	ID       string `json:"id,omitempty"`
	Function struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	} `json:"function"`
}

type tool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

type request struct {
	Model     string         `json:"model"`
	Messages  []msg          `json:"messages"`
	Tools     []tool         `json:"tools,omitempty"`
	Stream    bool           `json:"stream"`
	Think     bool           `json:"think"`
	KeepAlive string         `json:"keep_alive,omitempty"`
	Options   map[string]any `json:"options,omitempty"`
}

func (m *Model) Chat(ctx context.Context, msgs []shalom.Message, tools []shalom.Tool) (shalom.Message, error) {
	req := request{Model: m.Tag, Stream: false, Think: false, KeepAlive: m.KeepAlive, Options: map[string]any{"temperature": 0}}
	names := map[string]string{} // tool call id -> tool name
	for _, x := range msgs {
		o := msg{Role: x.Role, Content: x.Content}
		for _, tc := range x.ToolCalls {
			var c toolCall
			c.ID, c.Function.Name, c.Function.Arguments = tc.ID, tc.Name, tc.Arguments
			o.ToolCalls = append(o.ToolCalls, c)
			names[tc.ID] = tc.Name
		}
		if x.Role == "tool" {
			o.ToolName = names[x.ToolCallID]
		}
		req.Messages = append(req.Messages, o)
	}
	for _, t := range tools {
		var o tool
		o.Type = "function"
		o.Function.Name, o.Function.Description, o.Function.Parameters = t.Name, t.Description, t.Parameters
		req.Tools = append(req.Tools, o)
	}
	body, err := json.Marshal(req)
	if err != nil {
		return shalom.Message{}, err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, m.URL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return shalom.Message{}, err
	}
	hr.Header.Set("Content-Type", "application/json")
	resp, err := m.HTTP.Do(hr)
	if err != nil {
		return shalom.Message{}, fmt.Errorf("ollama at %s: %w (is `ollama serve` running?)", m.URL, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return shalom.Message{}, fmt.Errorf("ollama %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	var out struct {
		Message msg `json:"message"`
		Prompt  int `json:"prompt_eval_count"`
		Answer  int `json:"eval_count"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return shalom.Message{}, err
	}
	res := shalom.Message{Role: "assistant", Content: strings.TrimSpace(out.Message.Content), Tokens: out.Prompt + out.Answer}
	for i, c := range out.Message.ToolCalls {
		id := c.ID
		if id == "" {
			id = fmt.Sprintf("call_%d", i)
		}
		res.ToolCalls = append(res.ToolCalls, shalom.ToolCall{ID: id, Name: c.Function.Name, Arguments: c.Function.Arguments})
	}
	return res, nil
}

// Warm loads the model so the first real request isn't a cold start.
func (m *Model) Warm(ctx context.Context) error {
	body, _ := json.Marshal(map[string]any{"model": m.Tag, "keep_alive": m.KeepAlive})
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, m.URL+"/api/generate", bytes.NewReader(body))
	if err != nil {
		return err
	}
	resp, err := m.HTTP.Do(hr)
	if err != nil {
		return err
	}
	io.Copy(io.Discard, resp.Body)
	return resp.Body.Close()
}
