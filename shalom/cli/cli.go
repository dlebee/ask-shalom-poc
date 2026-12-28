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
	"time"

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

	live *live // Cursor, kept open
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
	p, err := Find(m.Bin)
	if err != nil {
		return nil, fmt.Errorf("%s isn't installed on this Mac", m.Bin)
	}
	m.Bin = p
	d, err := os.MkdirTemp("", "ask-shalom-cli-")
	if err != nil {
		return nil, err
	}
	m.Workdir = d
	if m.canLive() {
		m.live = &live{bin: m.Bin, model: m.Model, dir: d}
		go m.live.warm()
	}
	return m, nil
}

// Find also looks where these CLIs install themselves: an app opened from the Dock has a bare PATH.
func Find(bin string) (string, error) {
	if p, err := exec.LookPath(bin); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	for _, d := range []string{filepath.Join(home, ".local/bin"), "/opt/homebrew/bin", "/usr/local/bin"} {
		p := filepath.Join(d, bin)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", exec.ErrNotFound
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

// Close stops the CLI if it is kept open, and removes the empty work folder.
func (m *Model) Close() error {
	if m.live != nil {
		m.live.close()
	}
	return os.RemoveAll(m.Workdir)
}

const protocol = `
You can call tools. Answer with exactly ONE JSON object and nothing else, no code fences:
  {"tool": "<tool name>", "arguments": {...}}   to call one tool, or
  {"reply": "<text for the user>"}              to answer the user.
After a tool call you will see its result and answer again. These are your only tools: never use one of your own, and don't look at files.`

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

// These CLIs mostly answer in 2 to 5 seconds, but now and then one takes twenty, or never comes back.
var (
	hedgeAfter = 8 * time.Second  // then a second one is asked the same, and the first answer counts
	giveUp     = 45 * time.Second // for both
)

// Chat asks the CLI. Asking twice is safe: it only writes text, the tools are run by the caller.
func (m *Model) Chat(ctx context.Context, msgs []shalom.Message, tools []shalom.Tool) (shalom.Message, error) {
	system, prompt := render(msgs, tools)
	actx, cancel := context.WithTimeout(ctx, giveUp)
	defer cancel() // stops the slower one
	type answer struct {
		msg shalom.Message
		err error
	}
	got := make(chan answer, 2)
	ask := func() {
		a, err := m.once(actx, system, prompt)
		got <- answer{a, err}
	}
	if m.live != nil {
		go func() {
			a, err := m.live.ask(actx, system, prompt)
			if err != nil && actx.Err() == nil { // asked the ordinary way, it may still answer
				a, err = m.once(actx, system, prompt)
			}
			got <- answer{a, err}
		}()
	} else {
		go ask()
	}
	running := 1
	second := time.NewTimer(hedgeAfter)
	defer second.Stop()
	for {
		select {
		case <-second.C:
			running++
			go ask()
		case a := <-got:
			if running--; a.err == nil || running == 0 {
				return a.msg, m.why(ctx, actx, a.err)
			}
		case <-actx.Done():
			return shalom.Message{}, m.why(ctx, actx, actx.Err())
		}
	}
}

// why says it plainly when the model was too slow; err as it is otherwise.
func (m *Model) why(ctx, actx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case actx.Err() != nil:
		return fmt.Errorf("%s didn't answer within %d seconds. Try again, or pick another model for Shalom", m.Name(), int(giveUp.Seconds()))
	}
	return err
}

func (m *Model) once(ctx context.Context, system, prompt string) (shalom.Message, error) {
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
	cmd.WaitDelay = time.Second // a process it leaves behind may hold its output open
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil && !(errors.Is(err, exec.ErrWaitDelay) && json.Valid(out.Bytes())) {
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
			// Only the first object: some models write several calls in a row.
			if err := json.NewDecoder(strings.NewReader(s[i : j+1])).Decode(&v); err == nil {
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
