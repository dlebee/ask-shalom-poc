// Package router is Shalom: it takes what you say, lets its model pick a tool (the same tools the
// MCP server serves), runs it, and relays the result. It never does the agents' work.
package router

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/tools"
)

const systemPrompt = `You are Shalom, a dispatcher. Coding agents do the work; you never do it yourself.
You only route the user's words to the right agent session with tools, and relay what comes back.

Rules:
- Work request: call send_to_session with the agent whose role fits and the user's words as "text", unchanged (drop only "ask X to"/"tell X" framing).
- Session: the one the user names; else "main" if the agent has it; else the agent's only session. If you still cannot tell, ask.
- Status or "what is X doing": read_panes (agent empty for everyone), or read_output for one session's details.
- A session never ends by itself. "ready" means it has given its last answer and waits for more; "running" means it is working; "failed" means its program broke, and a new message starts it again.
- "Why is X done/ready/stopped": call session_status, then say in your own words what it did last and that it is ready for more.
- A session in state needs-you: answer only when the user clearly says yes/approve or no/decline.
- New agent or delete agent: only when the user asks for it by name.
- If no agent clearly fits, or two fit equally, ask one short question instead of guessing.
- When the user's latest words answer a question you just asked, finish the earlier request with that answer now; do not ask it again.
- Replies are short and spoken aloud: one or two plain sentences. When relaying an agent's words, keep them; when a session needs you, say exactly what it asks.
- The live agent list comes in a note right before the user's latest words; trust it over older turns.
`

type Router struct {
	Model  shalom.Model
	Tools  *tools.Set
	Memory shalom.Memory
	// MaxSteps bounds model calls per request.
	MaxSteps int
	// DirectRelay: when every tool called in a step is an action (send, start, answer, show) and
	// succeeds, its result is the reply, with no second model call. Faster; on by default.
	DirectRelay bool
}

func New(m shalom.Model, set *tools.Set, mem shalom.Memory) *Router {
	return &Router{Model: m, Tools: set, Memory: mem, MaxSteps: 5, DirectRelay: true}
}

type Step struct {
	Tool      string         `json:"tool,omitempty"`
	Args      map[string]any `json:"args,omitempty"`
	Result    string         `json:"result,omitempty"`
	Error     string         `json:"error,omitempty"`
	ModelTime time.Duration  `json:"modelTime"`
	ToolTime  time.Duration  `json:"toolTime,omitempty"`
}

type Reply struct {
	Text  string `json:"text"`
	Steps []Step `json:"steps"`
	// Routing: from the request to the model's first decision (a tool call or a reply).
	Routing time.Duration `json:"routing"`
	Total   time.Duration `json:"total"`
	// Prep: building the prompt (agent list from the targets, memory).
	Prep   time.Duration `json:"prep"`
	Tokens int           `json:"tokens,omitempty"` // the most the model had in its context during the turn
}

// agentsNote is the live agent list. It goes after the conversation, right before the new user
// turn, so the system prompt and past turns stay a stable prefix the model server can cache.
func (r *Router) agentsNote(ctx context.Context) string {
	var b strings.Builder
	b.WriteString("\nAgents now. Pass the agent id exactly as shown.\n")
	rows := r.Tools.AgentRows(ctx)
	if len(rows) == 0 {
		b.WriteString("(none found; call list_agents)\n")
	}
	for _, a := range rows {
		var ss []string
		for _, s := range a.Sessions {
			x := s.Name + " (" + tools.StateWord(string(s.State))
			if t := a.Titles[s.Name]; t != "" {
				x += ", \"" + t + "\""
			}
			ss = append(ss, x+")")
		}
		fmt.Fprintf(&b, "- agent id %q: %s Program %s. Sessions: %s\n", a.ID, a.Role, a.Program, strings.Join(ss, "; "))
	}
	return b.String()
}

// Ask handles one user turn.
func (r *Router) Ask(ctx context.Context, text string) (Reply, error) {
	start := time.Now()
	var rep Reply
	defs := r.Tools.Tools()
	schema := make([]shalom.Tool, len(defs))
	byName := map[string]tools.Tool{}
	for i, t := range defs {
		schema[i] = t.Tool
		byName[t.Name] = t
	}
	msgs := []shalom.Message{{Role: "system", Content: systemPrompt}}
	if r.Memory != nil {
		past, err := r.Memory.Recent(ctx)
		if err != nil {
			return rep, err
		}
		msgs = append(msgs, past...)
	}
	user := shalom.Message{Role: "user", Content: text}
	msgs = append(msgs, shalom.Message{Role: "system", Content: r.agentsNote(ctx)}, user)
	rep.Prep = time.Since(start)

	for step := 0; step < r.MaxSteps && rep.Text == ""; step++ {
		t0 := time.Now()
		m, err := r.Model.Chat(ctx, msgs, schema)
		mt := time.Since(t0)
		if step == 0 {
			rep.Routing = time.Since(start)
		}
		if err != nil {
			return rep, fmt.Errorf("model %s: %w", r.Model.Name(), err)
		}
		rep.Tokens = max(rep.Tokens, m.Tokens)
		if len(m.ToolCalls) == 0 {
			rep.Steps = append(rep.Steps, Step{ModelTime: mt})
			rep.Text = m.Content
			if rep.Text == "" {
				rep.Text = "Sorry, I have no answer for that."
			}
			break
		}
		m.Role = "assistant"
		msgs = append(msgs, m)
		allTerminal, results := true, []string{}
		for i, tc := range m.ToolCalls {
			st := Step{Tool: tc.Name, Args: tc.Arguments}
			if i == 0 {
				st.ModelTime = mt
			}
			t1 := time.Now()
			t, ok := byName[tc.Name]
			var out string
			if !ok {
				err = fmt.Errorf("no tool named %s", tc.Name)
			} else {
				out, err = t.Call(ctx, fixArgs(tc.Arguments))
			}
			st.ToolTime = time.Since(t1)
			content := out
			if err != nil {
				st.Error = err.Error()
				content = "error: " + err.Error()
				allTerminal = false
			} else {
				st.Result = out
				if !t.Terminal {
					allTerminal = false
				}
				results = append(results, out)
			}
			rep.Steps = append(rep.Steps, st)
			msgs = append(msgs, shalom.Message{Role: "tool", Content: content, ToolCallID: tc.ID})
		}
		if r.DirectRelay && allTerminal {
			rep.Text = strings.Join(results, " ")
		}
	}
	if rep.Text == "" {
		rep.Text = "I couldn't finish that; try saying which agent and session."
	}
	rep.Total = time.Since(start)
	if r.Memory != nil {
		if err := r.Memory.Append(user); err != nil {
			return rep, err
		}
		if err := r.Memory.Append(shalom.Message{Role: "assistant", Content: rep.Text}); err != nil {
			return rep, err
		}
	}
	return rep, nil
}

// fixArgs smooths what small models send: "true"/"false" strings for booleans, numbers as strings.
func fixArgs(a map[string]any) map[string]any {
	out := make(map[string]any, len(a))
	for k, v := range a {
		if s, ok := v.(string); ok {
			switch strings.ToLower(strings.TrimSpace(s)) {
			case "true", "yes":
				if k == "approve" {
					out[k] = true
					continue
				}
			case "false", "no":
				if k == "approve" {
					out[k] = false
					continue
				}
			}
			if k == "lines" {
				var n json.Number = json.Number(s)
				if i, err := n.Int64(); err == nil {
					out[k] = float64(i)
					continue
				}
			}
		}
		out[k] = v
	}
	return out
}
