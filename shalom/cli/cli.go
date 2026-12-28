// Package cli is a shalom.Model that runs a coding CLI already signed in on this machine, in its
// headless mode, so Shalom needs no API key: the Claude CLI (`claude -p`) or the Cursor CLI
// (`cursor-agent -p`). The CLI's own tools are turned off or read-only; Shalom's tools are offered in
// the prompt, and the model answers with one JSON object: a tool call or a reply.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

type Kind string

const (
	Claude Kind = "claude"
	Cursor Kind = "cursor"
)

type Model struct {
	Kind  Kind
	Model string // passed to --model; empty = the CLI's default
	Bin   string // default "claude" or "cursor-agent"
	// Workdir is an empty folder the CLI runs in, so it sees no project.
	Workdir string
}

func New(kind Kind, model string) (*Model, error) {
	m := &Model{Kind: kind, Model: model}
	switch kind {
	case Claude:
		m.Bin = "claude"
		if m.Model == "" {
			m.Model = "haiku" // fastest alias for a router
		}
	case Cursor:
		m.Bin = "cursor-agent"
	default:
		return nil, fmt.Errorf("unknown CLI model %q (claude, cursor)", kind)
	}
	bin, err := find(m.Bin)
	if err != nil {
		return nil, fmt.Errorf("%s is not installed: %w", m.Bin, err)
	}
	m.Bin = bin
	d, err := os.MkdirTemp("", "ask-shalom-cli-")
	if err != nil {
		return nil, err
	}
	m.Workdir = d
	return m, nil
}

// find also looks where CLIs install themselves: an app opened from the Dock has a bare PATH.
func find(name string) (string, error) {
	p, err := exec.LookPath(name)
	if err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	for _, d := range []string{filepath.Join(home, ".local/bin"), "/opt/homebrew/bin", "/usr/local/bin"} {
		if p, e := exec.LookPath(filepath.Join(d, name)); e == nil {
			return p, nil
		}
	}
	return "", err
}

// Installed tells whether the CLI of kind is on this machine.
func Installed(kind Kind) bool {
	_, err := find(map[Kind]string{Claude: "claude", Cursor: "cursor-agent"}[kind])
	return err == nil
}

func (m *Model) Name() string {
	if m.Model == "" {
		return string(m.Kind)
	}
	return string(m.Kind) + ":" + m.Model
}

func (m *Model) Capabilities() shalom.Capabilities {
	// Text in, text out through the CLI; tool calls are emulated with JSON.
	return shalom.Capabilities{Audio: false, ToolCalls: true, ContextTokens: 200000}
}

// Close removes the empty work folder.
func (m *Model) Close() error { return os.RemoveAll(m.Workdir) }

const protocol = `
You can call tools. Answer with exactly ONE JSON object and nothing else, no code fences:
  {"tool": "<tool name>", "arguments": {...}}   to call one tool, or
  {"reply": "<text for the user>"}              to answer the user.
After a tool call you will see its result and answer again.`

func render(msgs []shalom.Message, tools []shalom.Tool) (system, prompt string) {
	var sys, conv strings.Builder
	for _, x := range msgs {
		switch x.Role {
		case "system":
			sys.WriteString(x.Content + "\n")
		case "user":
			fmt.Fprintf(&conv, "USER: %s\n", x.Content)
		case "assistant":
			for _, tc := range x.ToolCalls {
				b, _ := json.Marshal(map[string]any{"tool": tc.Name, "arguments": tc.Arguments})
				fmt.Fprintf(&conv, "YOU: %s\n", b)
			}
			if x.Content != "" {
				b, _ := json.Marshal(map[string]any{"reply": x.Content})
				fmt.Fprintf(&conv, "YOU: %s\n", b)
			}
		case "tool":
			fmt.Fprintf(&conv, "TOOL RESULT: %s\n", x.Content)
		}
	}
	sys.WriteString(protocol + "\n\nTools:\n")
	for _, t := range tools {
		p, _ := json.Marshal(t.Parameters)
		fmt.Fprintf(&sys, "- %s: %s Parameters: %s\n", t.Name, t.Description, p)
	}
	conv.WriteString("YOU:")
	return sys.String(), conv.String()
}

func (m *Model) Chat(ctx context.Context, msgs []shalom.Message, tools []shalom.Tool) (shalom.Message, error) {
	system, prompt := render(msgs, tools)
	var cmd *exec.Cmd
	switch m.Kind {
	case Claude:
		args := []string{"-p", "--output-format", "json", "--tools", "", "--strict-mcp-config",
			"--no-session-persistence", "--disable-slash-commands", "--system-prompt", system}
		if m.Model != "" {
			args = append(args, "--model", m.Model)
		}
		cmd = exec.CommandContext(ctx, m.Bin, args...)
		cmd.Stdin = strings.NewReader(prompt)
	case Cursor:
		// No system-prompt flag: it goes first in the prompt. Ask mode is read-only.
		args := []string{"-p", "--output-format", "json", "--mode", "ask", "--trust", "--workspace", m.Workdir}
		if m.Model != "" {
			args = append(args, "--model", m.Model)
		}
		args = append(args, system+"\n\n"+prompt)
		cmd = exec.CommandContext(ctx, m.Bin, args...)
	}
	cmd.Dir = m.Workdir
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return shalom.Message{}, fmt.Errorf("%s: %w: %s", m.Bin, err, strings.TrimSpace(tail(stderr.String()+out.String())))
	}
	var res struct {
		Result  string `json:"result"`
		IsError bool   `json:"is_error"`
		Usage   struct {
			In     int `json:"input_tokens"`
			Read   int `json:"cache_read_input_tokens"`
			Create int `json:"cache_creation_input_tokens"`
			Out    int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		return shalom.Message{}, fmt.Errorf("%s: unreadable output: %w: %s", m.Bin, err, tail(out.String()))
	}
	if res.IsError {
		return shalom.Message{}, fmt.Errorf("%s: %s", m.Bin, res.Result)
	}
	a, err := Parse(res.Result)
	a.Tokens = res.Usage.In + res.Usage.Read + res.Usage.Create + res.Usage.Out
	return a, err
}

// Parse reads the model's JSON answer; plain text is taken as a reply.
func Parse(s string) (shalom.Message, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "{"); i >= 0 {
		if j := strings.LastIndex(s, "}"); j > i {
			var v struct {
				Tool      string         `json:"tool"`
				Arguments map[string]any `json:"arguments"`
				Reply     *string        `json:"reply"`
			}
			if err := json.Unmarshal([]byte(s[i:j+1]), &v); err == nil {
				switch {
				case v.Tool != "":
					if v.Arguments == nil {
						v.Arguments = map[string]any{}
					}
					return shalom.Message{Role: "assistant", ToolCalls: []shalom.ToolCall{{ID: "call_0", Name: v.Tool, Arguments: v.Arguments}}}, nil
				case v.Reply != nil:
					return shalom.Message{Role: "assistant", Content: *v.Reply}, nil
				}
			}
		}
	}
	if s == "" {
		return shalom.Message{}, errors.New("empty answer")
	}
	return shalom.Message{Role: "assistant", Content: s}, nil
}

func tail(s string) string {
	if len(s) > 600 {
		return "..." + s[len(s)-600:]
	}
	return s
}
