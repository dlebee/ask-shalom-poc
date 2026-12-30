package fake

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

// Model is a keyword router standing in for Shalom's real model. It speaks the same tool-call
// protocol, so the loop around it is the real one.
type Model struct {
	n    int
	name string
	size int
}

func (m *Model) Name() string {
	if m.name == "" {
		return "ollama:qwen3.5:4b"
	}
	return m.name
}

func (m *Model) Capabilities() shalom.Capabilities {
	return shalom.Capabilities{ToolCalls: true, ContextTokens: max(m.size, 32) * 1024}
}

type agentInfo struct {
	Name     string `json:"name"`
	Sessions []struct {
		Name  string `json:"name"`
		State string `json:"state"`
		Ask   string `json:"ask"`
	} `json:"sessions"`
}

func (m *Model) call(name string, args map[string]any) shalom.Message {
	m.n++
	return shalom.Message{Role: "assistant", ToolCalls: []shalom.ToolCall{{ID: fmt.Sprintf("c%d", m.n), Name: name, Arguments: args}}}
}

func say(text string) shalom.Message { return shalom.Message{Role: "assistant", Content: text} }

func (m *Model) Chat(ctx context.Context, msgs []shalom.Message, _ []shalom.Tool) (shalom.Message, error) {
	var user string
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			user = msgs[i].Content
			break
		}
	}
	last := msgs[len(msgs)-1]
	if strings.HasPrefix(last.Content, "News 1:") {
		return say(fmt.Sprintf("%d agents have news.", strings.Count(last.Content, "News "))), nil
	}
	if strings.Contains(strings.ToLower(user), "take your time") { // to see what waiting looks like
		select {
		case <-ctx.Done():
			return shalom.Message{}, ctx.Err()
		case <-time.After(15 * time.Second):
		}
	}
	if last.Role != "tool" {
		return m.call("list_agents", nil), nil
	}
	var call shalom.ToolCall
	for i := len(msgs) - 2; i >= 0; i-- {
		if len(msgs[i].ToolCalls) > 0 {
			call = msgs[i].ToolCalls[0]
			break
		}
	}
	var failed struct{ Error string }
	if json.Unmarshal([]byte(last.Content), &failed) == nil && failed.Error != "" {
		return say("I couldn't: " + failed.Error + "."), nil
	}
	agent, _ := call.Arguments["agent"].(string)
	sess, _ := call.Arguments["session"].(string)
	switch call.Name {
	case "list_agents":
		var out struct {
			Agents []agentInfo `json:"agents"` // shalom/tools' list_agents
		}
		_ = json.Unmarshal([]byte(last.Content), &out)
		return m.route(user, out.Agents), nil
	case "send_to_session":
		var r struct{ Sent string }
		_ = json.Unmarshal([]byte(last.Content), &r)
		return say(fmt.Sprintf("Sent to %s. I'll tell you when %s finishes.", agent, r.Sent)), nil
	case "start_session":
		var r struct{ Name string }
		_ = json.Unmarshal([]byte(last.Content), &r)
		return say(fmt.Sprintf("Started %s on %s.", r.Name, agent)), nil
	case "show_pane":
		var r struct{ Shown string }
		_ = json.Unmarshal([]byte(last.Content), &r)
		return say(fmt.Sprintf("Here's %s · %s, live on the right.", agent, r.Shown)), nil
	case "session_status":
		var out struct {
			Session struct{ Name, State, Ask string }
		}
		_ = json.Unmarshal([]byte(last.Content), &out)
		s := out.Session
		if s.State == "needs-you" {
			return say(fmt.Sprintf("%s wants your OK: %s", agent, s.Ask)), nil
		}
		return say(fmt.Sprintf("%s · %s is %s.", agent, s.Name, s.State)), nil
	case "answer":
		return say("Done."), nil
	}
	_ = sess
	return say("Done."), nil
}

var leadIn = regexp.MustCompile(`(?i)^(please\s+)?(ask|tell)\s+\w+\s+(to\s+)?`)

func (m *Model) route(user string, agents []agentInfo) shalom.Message {
	l := strings.ToLower(user)
	if len(agents) == 0 {
		return say("You have no agents yet. Create one with the + next to “Or talk to one directly”.")
	}
	if strings.Contains(l, "waiting on me") || strings.Contains(l, "need me") || strings.Contains(l, "needs me") || strings.Contains(l, "for me") {
		for _, a := range agents {
			for _, s := range a.Sessions {
				if s.State == "needs-you" {
					return m.call("session_status", map[string]any{"agent": a.Name, "session": s.Name})
				}
			}
		}
		return say("Nothing is waiting on you. " + summary(agents))
	}
	if strings.Contains(l, "side panel") {
		return m.call("set_screen", map[string]any{"action": map[bool]string{true: "close_panel", false: "open_panel"}[strings.Contains(l, "close")]})
	}
	if strings.Contains(l, "3d") {
		return m.call("set_screen", map[string]any{"action": map[bool]string{true: "3d_off", false: "3d_on"}[strings.Contains(l, "close") || strings.Contains(l, "off")]})
	}
	var target *agentInfo
	for i, a := range agents {
		if regexp.MustCompile(`\b` + regexp.QuoteMeta(strings.ToLower(a.Name)) + `\b`).MatchString(l) {
			target = &agents[i]
			break
		}
	}
	if target == nil {
		if strings.Contains(l, "status") || strings.Contains(l, "going on") || strings.Contains(l, "how are") {
			return say(summary(agents))
		}
		names := make([]string, len(agents))
		for i, a := range agents {
			names[i] = a.Name
		}
		return say("Which agent should get that? You have " + strings.Join(names, ", ") + ".")
	}
	sess := ""
	for _, s := range target.Sessions {
		if strings.Contains(l, strings.ToLower(s.Name)) {
			sess = s.Name
		}
	}
	if sess == "" && len(target.Sessions) > 0 {
		// The router's tools take a named session: the one that needs you, else running, else the first.
		sess = target.Sessions[0].Name
		for _, want := range []string{"running", "needs-you"} {
			for _, s := range target.Sessions {
				if s.State == want {
					sess = s.Name
				}
			}
		}
	}
	args := map[string]any{"agent": target.Name}
	if sess != "" {
		args["session"] = sess
	}
	switch {
	case strings.HasPrefix(l, "show") || strings.Contains(l, "show me"):
		return m.call("show_pane", args)
	case strings.Contains(l, "new session") || strings.Contains(l, "start a session"):
		args["session"] = fmt.Sprintf("s%d", len(target.Sessions)+1)
		args["prompt"] = user
		return m.call("start_session", args)
	}
	args["text"] = strings.TrimSpace(leadIn.ReplaceAllString(user, ""))
	return m.call("send_to_session", args)
}

func summary(agents []agentInfo) string {
	var parts []string
	for _, a := range agents {
		var ss []string
		for _, s := range a.Sessions {
			ss = append(ss, s.Name+" "+s.State)
		}
		if len(ss) == 0 {
			ss = []string{"no sessions"}
		}
		parts = append(parts, a.Name+" ("+strings.Join(ss, ", ")+")")
	}
	return "Your agents: " + strings.Join(parts, "; ") + "."
}

// Memory keeps Shalom's own conversation in memory, the last 40 turns.
type Memory struct {
	mu   sync.Mutex
	msgs []shalom.Message
}

func (m *Memory) Append(msg shalom.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.msgs = append(m.msgs, msg)
	if len(m.msgs) > 40 {
		m.msgs = m.msgs[len(m.msgs)-40:]
	}
	return nil
}

func (m *Memory) Recent(context.Context) ([]shalom.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]shalom.Message(nil), m.msgs...), nil
}

// Voice is a stub shalom.Voice: it "hears" canned sentences word by word and speaks nothing.
type Voice struct {
	mu  sync.Mutex
	n   int
	off atomic.Bool
}

// Mute implements shalom.VoiceMuter.
func (v *Voice) Mute(on bool) { v.off.Store(on) }

var phrases = []string{
	"Ask builder to run the tests on the login fix, and tell me when they're green",
	"Anything waiting on me?",
	"Show me builder's test output",
}

func (v *Voice) Listen(ctx context.Context) (<-chan shalom.Transcript, error) {
	ch := make(chan shalom.Transcript)
	go func() {
		defer close(ch)
		for {
			for v.off.Load() {
				if !sleep(ctx, 100*time.Millisecond) {
					return
				}
			}
			v.mu.Lock()
			p := phrases[v.n%len(phrases)]
			v.n++
			v.mu.Unlock()
			words := strings.Fields(p)
			for i := range words {
				tr := shalom.Transcript{Text: strings.Join(words[:i+1], " "), Final: i == len(words)-1}
				select {
				case ch <- tr:
				case <-ctx.Done():
					return
				}
				if !sleep(ctx, 170*time.Millisecond) {
					return
				}
			}
			if !sleep(ctx, 4*time.Second) {
				return
			}
		}
	}()
	return ch, nil
}

func (*Voice) Speak(ctx context.Context, text string) error {
	sleep(ctx, min(time.Duration(len(text))*25*time.Millisecond, 3*time.Second))
	return nil
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-ctx.Done():
		return false
	}
}
