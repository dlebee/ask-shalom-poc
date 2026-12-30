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
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

// DefaultModel won the routing test in E017 (20/20, median 1.76 s on an M3 Pro).
const DefaultModel = "qwen3.5:4b"

type Model struct {
	URL       string // empty: Server()
	Tag       string // e.g. qwen3.5:4b
	KeepAlive string // how long Ollama keeps it loaded; default 30m
	// Context is how many tokens the model gets to work with; 0: DefaultContext. More takes more memory.
	Context int
	HTTP    *http.Client
}

// DefaultContext is plenty for Shalom's own conversation, which is compacted as it grows.
const DefaultContext = 32768

func New(tag string) *Model {
	if tag == "" {
		tag = DefaultModel
	}
	return &Model{Tag: tag, KeepAlive: "30m", HTTP: http.DefaultClient}
}

var server atomic.Value // the address set with Use

// Use has every Model without its own URL ask the Ollama at addr, such as spark.local or
// http://10.0.0.5:11434. Empty: $OLLAMA_HOST, else this machine.
func Use(addr string) error {
	u, err := address(addr)
	if err != nil {
		return err
	}
	server.Store(u)
	return nil
}

func address(a string) (string, error) {
	a = strings.TrimSpace(a)
	if a == "" {
		return "", nil
	}
	if !strings.Contains(a, "://") {
		a = "http://" + a
	}
	u, err := url.Parse(a)
	if err != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" || u.User != nil {
		return "", fmt.Errorf("%q isn't an address like spark.local or http://10.0.0.5:11434", a)
	}
	if u.Port() == "" && u.Scheme == "http" {
		u.Host += ":11434"
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// Server is the Ollama in use.
func Server() string {
	if u, _ := server.Load().(string); u != "" {
		return u
	}
	if u, err := address(os.Getenv("OLLAMA_HOST")); err == nil && u != "" {
		return u
	}
	return "http://127.0.0.1:11434"
}

// Where is the machine Server is on; empty: this one.
func Where() string {
	u, err := url.Parse(Server())
	if err != nil {
		return ""
	}
	switch h := u.Hostname(); h {
	case "localhost", "127.0.0.1", "::1", "0.0.0.0":
		return ""
	default:
		return h
	}
}

func (m *Model) url() string {
	if m.URL != "" {
		return m.URL
	}
	return Server()
}

func (m *Model) Name() string { return "ollama:" + m.Tag }

func (m *Model) Capabilities() shalom.Capabilities {
	// Qwen3.5 small models take text and images, not audio; tool calls are native.
	return shalom.Capabilities{Audio: false, ToolCalls: true, ContextTokens: m.context()}
}

func (m *Model) context() int {
	if m.Context > 0 {
		return m.Context
	}
	return DefaultContext
}

type msg struct {
	Role      string     `json:"role"`
	Content   string     `json:"content"`
	Images    [][]byte   `json:"images,omitempty"`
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
	return m.chat(ctx, msgs, tools, 0)
}

func (m *Model) post(ctx context.Context, req request) ([]byte, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, m.url()+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Content-Type", "application/json")
	resp, err := m.HTTP.Do(hr)
	if err != nil {
		return nil, fmt.Errorf("ollama at %s: %w (is `ollama serve` running?)", m.url(), err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ollama %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return b, nil
}

// chat answers in at most most tokens; 0: as many as it takes.
func (m *Model) chat(ctx context.Context, msgs []shalom.Message, tools []shalom.Tool, most int) (shalom.Message, error) {
	req := request{Model: m.Tag, Stream: false, Think: false, KeepAlive: m.KeepAlive, Options: map[string]any{"temperature": 0, "num_ctx": m.context()}}
	if most > 0 {
		req.Options["num_predict"] = most
	}
	names := map[string]string{} // tool call id -> tool name
	look := shalom.Pictures(msgs)
	if len(look) > 0 && !m.sees(ctx) {
		msgs, look = shalom.Unseen(msgs), nil
	}
	if len(look) > 0 && most == 0 { // with one, it was seen to go on describing it for minutes
		req.Options["num_predict"] = 600
	}
	for i, x := range msgs {
		o := msg{Role: x.Role, Content: x.Content}
		for _, p := range look[i] {
			o.Images = append(o.Images, smaller(p.Data))
		}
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
	b, err := m.post(ctx, req)
	if err != nil && strings.Contains(err.Error(), "XML syntax error") { // a small model's slip in writing a tool call
		req.Options["temperature"] = 0.4 // at 0 it would only slip again
		b, err = m.post(ctx, req)
	}
	if err != nil {
		return shalom.Message{}, err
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

// sees: the model can look at pictures.
func (m *Model) sees(ctx context.Context) bool {
	var show struct{ Capabilities []string }
	return m.ask(ctx, http.MethodPost, "/api/show", map[string]string{"model": m.Tag}, &show) == nil && slices.Contains(show.Capabilities, "vision")
}

// Warm has the model read the instructions and tools before the first request. That is most of what it reads,
// and Ollama goes on from there in later ones. It keeps a point to go on from only where two requests part
// ways, so it takes two, which part right after the instructions, as real ones do: some go on with a note,
// some with the user. Without, each of the first few messages waits for all of it again.
func (m *Model) Warm(system string, tools []shalom.Tool) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		hello := shalom.Message{Role: "user", Content: "Hello."}
		for _, rest := range [][]shalom.Message{{hello}, {{Role: "system", Content: "Note."}, hello}} {
			if _, err := m.chat(ctx, append([]shalom.Message{{Role: "system", Content: system}}, rest...), tools, 1); err != nil {
				return
			}
		}
	}()
}

// Installed are the models on this machine's Ollama that can call tools, with how much context each can
// take.
func Installed(ctx context.Context) (map[string]int, error) {
	m := New("")
	var tags struct {
		Models []struct{ Name string }
	}
	if err := m.ask(ctx, http.MethodGet, "/api/tags", nil, &tags); err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, t := range tags.Models {
		var show struct {
			Capabilities []string
			Info         map[string]any `json:"model_info"`
		}
		if err := m.ask(ctx, http.MethodPost, "/api/show", map[string]string{"model": t.Name}, &show); err != nil || !slices.Contains(show.Capabilities, "tools") {
			continue
		}
		most := DefaultContext
		for k, v := range show.Info {
			if n, ok := v.(float64); ok && strings.HasSuffix(k, ".context_length") {
				most = int(n)
			}
		}
		out[t.Name] = most
	}
	return out, nil
}

func (m *Model) ask(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, m.url()+path, body)
	if err != nil {
		return err
	}
	resp, err := m.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ollama %s: %s", path, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
