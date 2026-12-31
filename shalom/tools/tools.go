// Package tools is the one set of tools Ask Shalom offers: the MCP server serves them to any MCP
// client, and Shalom's router calls the same functions in process. Each tool works on every target
// the client knows, through target.Target only.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/files"
	"github.com/dlebee/ask-shalom-poc/pictures"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/target"
)

// RoleAnnotation, when set on an Agent, says what it's for; Shalom shows it to its model so it can
// pick an agent from what you ask. Proposed in NOTES-shalom.md.
const RoleAnnotation = "askshalom.ai/role"

// Tool is one tool: its description for models and MCP, and its handler.
type Tool struct {
	shalom.Tool
	// Terminal tools are actions whose result is the whole answer (sent, started, answered): the
	// router may relay their result without asking the model again.
	Terminal bool
	Call     func(ctx context.Context, args map[string]any) (string, error)
}

// ManageActions are what manage_session can do.
var ManageActions = []string{"take_over", "give_back", "done", "not_done", "snooze", "archive", "rename"}

// ScreenActions are what set_screen can do, and what it says then.
var ScreenActions = map[string]string{"open_panel": "Here it is.", "close_panel": "Closed.", "3d_on": "Here is the 3D view.", "3d_off": "The 3D view is closed."}

// AllSessions stands for every session of an agent.
const AllSessions = "all"

// ShowPane is called by show_pane; a UI sets it to bring a pane forward. Nil: show_pane just
// returns the pane.
type ShowPane func(targetName string, agent target.AgentRef, pane session.Pane)

// Set is the tools over a list of targets.
type Set struct {
	refs   []target.Ref
	OnShow ShowPane
	// OnFile opens one of a session's files on the user's screen; nil where there is no screen.
	OnFile func(tgt string, a target.AgentRef, sessionName, path string)
	// Waiting is what a session waits for, if the app found out where the session's own program doesn't tell. Nil: nothing.
	Waiting func(tgt string, a target.AgentRef, sessionName string) string
	// OnAside gets the answer to a side question, or why there is none; the tool doesn't wait for it then. Nil: it waits.
	OnAside func(tgt string, a target.AgentRef, sessionName, says string, err error)
	// Manage does with a session (or "all") what isn't said to it: one of ManageActions. Nil where there is no app.
	// No agent is the user's computer.
	Manage func(ctx context.Context, tgt string, a target.AgentRef, sessionName, action, title string) (string, error)
	// SetVoice changes how Shalom itself speaks, and says how it does now. Nil where there is no app.
	SetVoice func(speaker, pace string) (string, error)
	// SetModel has a session go on with another model or effort; empty is as it was. It says what it uses then. Nil where there is no app.
	SetModel func(ctx context.Context, tgt string, a target.AgentRef, sessionName, model, effort string) (string, error)
	// SetReminder has the app say what waits for the user every so many minutes; 0: never. Nil where there is no app.
	SetReminder func(minutes int) (string, error)
	// SetScreen changes what the app shows: one of ScreenActions. Nil where there is no app.
	SetScreen func(action string) error
	// ShowApp brings a program of the user's computer to the front, by what they call it, and says its name. One that isn't running is
	// only started with start. Nil where there is no app.
	ShowApp  func(name string, start bool) (string, error)
	Speakers []string // who can speak
	// Open opens a target from its ref; nil is target.Open (the registered platforms).
	Open target.Opener

	mu      sync.Mutex
	targets map[string]target.Target
	clients map[string]target.SessionClient // "target/ns/name"
	index   []entry
	indexAt time.Time
	// details: what the session services say, per agent key; refreshed with the index.
	details   map[string]details
	detailsAt time.Time
	// IndexTTL is how long the agent list is reused before asking the targets again.
	IndexTTL time.Duration
}

type details struct {
	waits  map[string]bool   // sessions that stopped and need the user, by name
	titles map[string]string // by session
	owners map[string]string // by session, as in session.Session
	in     map[string]string // by session: its workspace, where that isn't session.DefaultWorkspace
	work   []session.Workspace
	login  string // nobody is signed in, and why that matters
}

type entry struct {
	Target string   `json:"target"`
	Agent  v1.Agent `json:"-"`
}

func New(refs []target.Ref) *Set {
	return &Set{refs: refs, targets: map[string]target.Target{}, clients: map[string]target.SessionClient{}, IndexTTL: 5 * time.Second}
}

// Close closes cached session clients.
func (s *Set) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	for k, c := range s.clients {
		errs = append(errs, c.Close())
		delete(s.clients, k)
	}
	return errors.Join(errs...)
}

func (s *Set) target(ctx context.Context, name string) (target.Target, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.targets[name]; ok {
		return t, nil
	}
	for _, r := range s.refs {
		if r.Name == name {
			open := s.Open
			if open == nil {
				open = target.Open
			}
			t, err := open(ctx, r)
			if err != nil {
				return nil, err
			}
			s.targets[name] = t
			return t, nil
		}
	}
	return nil, fmt.Errorf("no target named %q (known: %s)", name, strings.Join(s.targetNames(), ", "))
}

func (s *Set) targetNames() []string {
	out := make([]string, 0, len(s.refs))
	for _, r := range s.refs {
		out = append(out, r.Name)
	}
	return out
}

// agents lists every agent on every target, in parallel; cached for IndexTTL.
func (s *Set) agents(ctx context.Context, fresh bool) ([]entry, []string) {
	s.mu.Lock()
	if !fresh && s.index != nil && time.Since(s.indexAt) < s.IndexTTL {
		idx := s.index
		s.mu.Unlock()
		return idx, nil
	}
	s.mu.Unlock()
	type res struct {
		name string
		as   []v1.Agent
		err  error
	}
	ch := make(chan res, len(s.refs))
	for _, r := range s.refs {
		go func() {
			t, err := s.target(ctx, r.Name)
			if err != nil {
				ch <- res{r.Name, nil, err}
				return
			}
			as, err := t.ListAgents(ctx, "")
			ch <- res{r.Name, as, err}
		}()
	}
	var idx []entry
	var problems []string
	for range s.refs {
		r := <-ch
		if r.err != nil {
			problems = append(problems, fmt.Sprintf("target %s: %v", r.name, r.err))
			continue
		}
		for _, a := range r.as {
			idx = append(idx, entry{Target: r.name, Agent: a})
		}
	}
	sort.Slice(idx, func(i, j int) bool {
		a, b := idx[i], idx[j]
		if a.Agent.Metadata.Name != b.Agent.Metadata.Name {
			return a.Agent.Metadata.Name < b.Agent.Metadata.Name
		}
		return a.Target+a.Agent.Metadata.Namespace < b.Target+b.Agent.Metadata.Namespace
	})
	s.mu.Lock()
	s.index, s.indexAt = idx, time.Now()
	s.mu.Unlock()
	return idx, problems
}

func (s *Set) invalidate() {
	s.mu.Lock()
	s.index, s.details = nil, nil
	s.mu.Unlock()
}

// resolve finds one agent from "name", "namespace/name" or "target/namespace/name", plus an
// optional target argument.
func (s *Set) resolve(ctx context.Context, spec, tgt string) (entry, error) {
	if spec == "" {
		return entry{}, errors.New("agent is required")
	}
	parts := strings.Split(spec, "/")
	var ns, name string
	switch len(parts) {
	case 1:
		name = parts[0]
	case 2:
		ns, name = parts[0], parts[1]
	case 3:
		tgt, ns, name = parts[0], parts[1], parts[2]
	default:
		return entry{}, fmt.Errorf("bad agent %q: use name, namespace/name or target/namespace/name", spec)
	}
	for _, fresh := range []bool{false, true} {
		idx, problems := s.agents(ctx, fresh)
		var hits []entry
		for _, e := range idx {
			m := e.Agent.Metadata
			if strings.EqualFold(m.Name, name) && (ns == "" || m.Namespace == ns) && (tgt == "" || e.Target == tgt) {
				hits = append(hits, e)
			}
		}
		if len(hits) == 1 {
			return hits[0], nil
		}
		if len(hits) > 1 {
			var c []string
			for _, h := range hits {
				c = append(c, h.Target+"/"+h.Agent.Metadata.Namespace+"/"+h.Agent.Metadata.Name)
			}
			return entry{}, fmt.Errorf("agent %q is ambiguous: %s. Say which one", spec, strings.Join(c, ", "))
		}
		// Models sometimes mix the parts up ("builder/team/prod"): match an agent whose name is one
		// of the parts and whose target and namespace, if named, are among the others.
		if len(parts) > 1 {
			for _, e := range idx {
				m := e.Agent.Metadata
				if slices.ContainsFunc(parts, func(p string) bool { return strings.EqualFold(p, m.Name) }) {
					ok := true
					for _, p := range parts {
						if !strings.EqualFold(p, m.Name) && p != m.Namespace && p != e.Target {
							ok = false
						}
					}
					if ok {
						hits = append(hits, e)
					}
				}
			}
			if len(hits) == 1 {
				return hits[0], nil
			}
		}
		if fresh {
			msg := fmt.Sprintf("no agent %q", spec)
			if len(problems) > 0 {
				msg += " (" + strings.Join(problems, "; ") + ")"
			}
			return entry{}, errors.New(msg)
		}
	}
	panic("unreachable")
}

func (s *Set) sessions(ctx context.Context, e entry) (target.SessionClient, error) {
	m := e.Agent.Metadata
	key := e.Target + "/" + m.Namespace + "/" + m.Name
	s.mu.Lock()
	if c, ok := s.clients[key]; ok {
		s.mu.Unlock()
		return c, nil
	}
	s.mu.Unlock()
	t, err := s.target(ctx, e.Target)
	if err != nil {
		return nil, err
	}
	c, err := t.Sessions(ctx, target.AgentRef{Namespace: m.Namespace, Name: m.Name})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.clients[key]; ok {
		c.Close()
		return old, nil
	}
	s.clients[key] = c
	return c, nil
}

// dropClient forgets a session client after an error, so the next call reconnects.
func (s *Set) dropClient(e entry) {
	m := e.Agent.Metadata
	key := e.Target + "/" + m.Namespace + "/" + m.Name
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.clients[key]; ok {
		c.Close()
		delete(s.clients, key)
	}
}

func agentName(e entry) string {
	return e.Agent.Metadata.Name
}

// place is what to call a session: one of the user's own computer goes by its name alone.
func place(e entry, c target.SessionClient, name string) string {
	if _, here := c.(target.Here); here {
		return name
	}
	return agentName(e) + "/" + name
}

// withSession resolves the agent and runs f with its session client.
func (s *Set) withSession(ctx context.Context, args map[string]any, f func(e entry, c target.SessionClient) (string, error)) (string, error) {
	e, err := s.resolve(ctx, str(args, "agent"), str(args, "target"))
	if err != nil {
		return "", err
	}
	c, err := s.sessions(ctx, e)
	if err != nil {
		return "", err
	}
	out, err := f(e, c)
	if err != nil && ctx.Err() == nil && !isUserError(err) {
		s.dropClient(e)
	}
	return out, err
}

func isUserError(err error) bool {
	m := err.Error()
	return strings.Contains(m, "no session") || strings.Contains(m, "not waiting") || strings.Contains(m, "already exists") || strings.Contains(m, "workspace")
}

// Tools returns the tool list, in a stable order.
func (s *Set) Tools() []Tool {
	agentP := prop("string", "The agent: its name, or namespace/name, or target/namespace/name when a name is on several targets.")
	sessionP := prop("string", "The session name inside the agent. Use the one the user names; if none, the agent's only or main session.")
	targetP := prop("string", "Optional target name, when the user names one.")
	cpuP := prop("string", "Optional number of CPUs, such as 4.")
	memP := prop("string", "Optional memory, such as 8Gi.")
	diskP := prop("string", "Optional disk size, such as 50Gi.")
	all := []Tool{
		{Tool: shalom.Tool{Name: "list_targets", Description: "List the targets (platforms) this client knows and whether each answers.", Parameters: obj(nil)},
			Call: s.listTargets},
		{Tool: shalom.Tool{Name: "list_hosts", Description: "List the hosts (machines, nodes, workers) of one target, or of every target when target is empty: each one's name, CPUs and memory, and the agents on it. Use it for any question about hosts, machines or where an agent runs.",
			Parameters: obj(map[string]any{"target": targetP})},
			Call: s.listHosts},
		{Tool: shalom.Tool{Name: "list_agents", Description: "List the agents on every target: name, what each is for, its program, its size and its sessions with their states.",
			Parameters: obj(map[string]any{"target": targetP, "namespace": prop("string", "Optional namespace.")})},
			Call: s.listAgents},
		{Tool: shalom.Tool{Name: "list_sessions", Description: "List one agent's sessions and their states (ready, running, needs-you, failed).",
			Parameters: obj(map[string]any{"agent": agentP, "target": targetP}, "agent")},
			Call: s.listSessions},
		{Tool: shalom.Tool{Name: "session_status", Description: "Status of one session: its state and what that means, who has it, its last words, and what it asks if it needs you. Use it for 'why is it done' questions.",
			Parameters: obj(map[string]any{"agent": agentP, "session": sessionP, "target": targetP}, "agent", "session")},
			Call: s.sessionStatus},
		{Tool: shalom.Tool{Name: "ask_session", Description: "Ask a session a side question about its work: status, progress, reasons, what is left. It answers from what it knows and its work goes on undisturbed. Only when the user says to ask it.",
			Parameters: obj(map[string]any{"agent": agentP, "session": sessionP, "question": prop("string", "The question."), "target": targetP}, "agent", "session", "question")},
			Terminal: true, Call: s.askSession},
		{Tool: shalom.Tool{Name: "read_output", Description: "Read the last thing the agent said in one session.",
			Parameters: obj(map[string]any{"agent": agentP, "session": sessionP, "lines": prop("integer", "How many recent lines; default 30."), "target": targetP}, "agent", "session")},
			Call: s.readOutput},
		{Tool: shalom.Tool{Name: "read_panes", Description: "Read the status panes (one line per session) of one agent, or of every agent when agent is empty. Use it for 'what is going on' questions.",
			Parameters: obj(map[string]any{"agent": prop("string", "Optional agent; empty for all agents."), "target": targetP})},
			Call: s.readPanes},
		{Tool: shalom.Tool{Name: "show_pane", Description: "Bring one session forward on the user's screen and make it the current one. Also for 'open the vault session', 'switch to it' and 'let's talk about it'.",
			Parameters: obj(map[string]any{"agent": agentP, "session": sessionP, "target": targetP}, "agent", "session")},
			Terminal: true, Call: s.showPane},
		{Tool: shalom.Tool{Name: "show_file", Description: "Open a page or file an agent already made (a report, dashboard, picture or document) on the user's screen. Use it for 'show me the report'. To have a new page made, send the request to the agent: it can show pages on its pane.",
			Parameters: obj(map[string]any{"agent": agentP, "session": sessionP, "file": prop("string", "Its name or part of it; empty for the page on its pane, or the newest report."), "target": targetP}, "agent", "session")},
			Terminal: true, Call: s.showFile},
		{Tool: shalom.Tool{Name: "send_to_session", Description: "Send the user's words to one session of one agent, as typed input. Pass the user's request through as they said it; do not do the work yourself.",
			Parameters: obj(map[string]any{"agent": agentP, "session": sessionP, "text": prop("string", "The words to send, as the user said them."), "target": targetP}, "agent", "session", "text")},
			Terminal: true, Call: s.sendToSession},
		{Tool: shalom.Tool{Name: "start_session", Description: "Start a new session, in an agent or in one of its workspaces, optionally with a first prompt. On the user's own computer: any folder, and a prompt is needed (ask for it).",
			Parameters: obj(map[string]any{"agent": prop("string", "The agent. Leave it out when the user names only a workspace."), "workspace": prop("string", "Optional workspace, when the user names one."), "session": prop("string", "Name for the new session; optional."), "prompt": prop("string", "Optional first words for the session."), "target": targetP})},
			Terminal: true, Call: s.startSession},
		{Tool: shalom.Tool{Name: "add_workspace", Description: "Add a workspace (project) to an existing agent: a clone of a public git repo, or an empty folder. Only when the user asks for it.",
			Parameters: obj(map[string]any{"agent": agentP, "repo": prop("string", "Its https git URL; empty for a folder."), "name": prop("string", "Its name; optional with a repo."), "target": targetP}, "agent")},
			Terminal: true, Call: s.addWorkspace},
		{Tool: shalom.Tool{Name: "answer", Description: "Answer a session that needs you (state needs-you): approve or decline what it asks. Only when the user clearly says yes or no.",
			Parameters: obj(map[string]any{"agent": agentP, "session": sessionP, "approve": prop("boolean", "true to approve, false to decline."), "target": targetP}, "agent", "session", "approve")},
			Terminal: true, Call: s.answer},
		{Tool: shalom.Tool{Name: "stop_session", Description: "Stop (end) one session of an agent. Only when the user asks to stop it.",
			Parameters: obj(map[string]any{"agent": agentP, "session": sessionP, "target": targetP}, "agent", "session")},
			Terminal: true, Call: s.stopSession},
		{Tool: shalom.Tool{Name: "create_agent", Description: "Create a new agent on a target. Only when the user asks for a new agent. The user decides its size: leave out what they did not say, and it tells you what to ask them.",
			Parameters: obj(map[string]any{
				"name": prop("string", "Agent name."), "namespace": prop("string", "Namespace. Leave it out unless the user names one: agents go in "+v1.AgentsNamespace+"."),
				"program": map[string]any{"type": "string", "description": "The agent program.", "enum": []any{"claude", "grok"}},
				"model":   prop("string", "Optional model for the program."), "role": prop("string", "Optional: what the agent is for."),
				"target": prop("string", "Target name; required when there is more than one target."),
				"repo":   prop("string", "Optional public https git URL cloned into the agent's workspace."),
				"cpu":    cpuP, "memory": memP, "disk": prop("string", "Optional size the disk starts with, such as 50Gi; it can only grow later."),
				"host":        prop("string", "Optional host to put it on, when the user names one (list_hosts knows them)."),
				"useDefaults": prop("boolean", "True only once the user has said that the default size is fine."),
				"autoApprove": prop("boolean", "Optional: run the agent's commands without asking (only when the user asks for it)."),
			}, "name", "program")},
			Terminal: true, Call: s.createAgent},
		{Tool: shalom.Tool{Name: "resize_agent", Description: "Change an existing agent's CPUs, memory or disk. The agent restarts and keeps its files, conversations and sign-in; a disk can only grow. Only when the user asks for it. list_agents says the size it has now.",
			Parameters: obj(map[string]any{"agent": agentP, "cpu": cpuP, "memory": memP, "disk": diskP, "target": targetP,
				"interrupt": prop("boolean", "True only once the user has said that sessions working right now may be interrupted.")}, "agent")},
			Terminal: true, Call: s.resizeAgent},
		{Tool: shalom.Tool{Name: "delete_agent", Description: "Delete an agent and its workload. Only when the user asks for it by name.",
			Parameters: obj(map[string]any{"agent": agentP, "target": targetP}, "agent")},
			Terminal: true, Call: s.deleteAgent},
	}
	if s.Manage != nil {
		acts := []any{}
		for _, a := range ManageActions {
			acts = append(acts, a)
		}
		all = append(all, Tool{Tool: shalom.Tool{Name: "manage_session", Description: "Take over (own) a session of the user's computer from Claude Desktop, give it back, mark it done for now or not_done, snooze it, archive or rename it. Nothing is said to the session.",
			Parameters: obj(map[string]any{"agent": agentP, "session": prop("string", "The session; \"all\" to take over or give back every one."), "action": map[string]any{"type": "string", "enum": acts, "description": "done: the user has finished with it for now. snooze: they want it later, or to be reminded of it. give_back: only when they say to give it back."}, "title": prop("string", "rename: its new name."), "minutes": prop("integer", "snooze: for how long."), "target": targetP}, "agent", "session", "action")},
			Terminal: true, Call: s.manageSession})
	}
	if s.SetModel != nil {
		all = append(all, Tool{Tool: shalom.Tool{Name: "set_model", Description: "Change the model or the effort a session uses, when the user asks for that. Nothing is said to the session.",
			Parameters: obj(map[string]any{"agent": agentP, "session": prop("string", "The session."), "model": prop("string", "Like \"sonnet\"; left out when only the effort changes."), "effort": map[string]any{"type": "string", "enum": []any{"low", "medium", "high", "xhigh", "max"}, "description": "Only if they say one."}, "target": targetP}, "agent", "session")},
			Terminal: true, Call: func(ctx context.Context, args map[string]any) (string, error) {
				if str(args, "model") == "" && str(args, "effort") == "" {
					return "", errors.New("say which model or effort")
				}
				e, err := s.resolve(ctx, str(args, "agent"), str(args, "target"))
				if err != nil {
					return "", err
				}
				defer s.invalidate()
				return s.SetModel(ctx, e.Target, target.AgentRef{Namespace: e.Agent.Metadata.Namespace, Name: e.Agent.Metadata.Name}, str(args, "session"), str(args, "model"), str(args, "effort"))
			}})
	}
	if s.SetReminder != nil {
		all = append(all, Tool{Tool: shalom.Tool{Name: "set_reminder", Description: "How often you tell the user, by yourself, what is waiting for them. When they ask for that, or for less or none of it.",
			Parameters: obj(map[string]any{"minutes": prop("integer", "Every so many minutes; 0 for never.")}, "minutes")},
			Terminal: true, Call: func(_ context.Context, args map[string]any) (string, error) {
				n, ok := args["minutes"].(float64)
				if !ok {
					return "", errors.New("minutes is required, as a number; 0 is never")
				}
				return s.SetReminder(int(n))
			}})
	}
	if s.SetScreen != nil {
		all = append(all, Tool{Tool: shalom.Tool{Name: "set_screen", Description: "Open or close the side panel on the right, when no session is named ('open this session'), or turn the 3D view on or off.",
			Parameters: obj(map[string]any{"action": map[string]any{"type": "string", "enum": []any{"open_panel", "close_panel", "3d_on", "3d_off"}}}, "action")},
			Terminal: true, Call: func(_ context.Context, args map[string]any) (string, error) {
				says, ok := ScreenActions[str(args, "action")]
				if !ok {
					return "", errors.New("action must be open_panel, close_panel, 3d_on or 3d_off")
				}
				return says, s.SetScreen(str(args, "action"))
			}})
	}
	if s.ShowApp != nil {
		all = append(all, Tool{Tool: shalom.Tool{Name: "show_app", Description: "Bring a program of the user's computer to the front: 'show the office software', 'open Chrome'. Also your own window: \"Ask Shalom\". Not for sessions.",
			Parameters: obj(map[string]any{"app": prop("string", "What they call it."), "start": prop("boolean", "They want it started if it isn't running.")}, "app")},
			Terminal: true, Call: func(_ context.Context, args map[string]any) (string, error) {
				start, _ := args["start"].(bool)
				name, err := s.ShowApp(str(args, "app"), start)
				if err != nil {
					return "", err
				}
				return "Here is " + name + ".", nil
			}})
	}
	if s.SetVoice != nil {
		who := []any{}
		for _, x := range s.Speakers {
			who = append(who, x)
		}
		all = append(all, Tool{Tool: shalom.Tool{Name: "set_voice", Description: "Change your own voice or how fast you speak, when the user asks for that.",
			Parameters: obj(map[string]any{"speaker": map[string]any{"type": "string", "enum": who}, "pace": map[string]any{"type": "string", "enum": []any{"slower", "faster", "normal"}}})},
			Terminal: true, Call: func(_ context.Context, args map[string]any) (string, error) {
				return s.SetVoice(str(args, "speaker"), str(args, "pace"))
			}})
	}
	return all
}

func (s *Set) manageSession(ctx context.Context, args map[string]any) (string, error) {
	name, act := str(args, "session"), str(args, "action")
	var e entry
	if strings.EqualFold(str(args, "agent"), AllSessions) { // small models say it there. Only the computer has such sessions
		name = AllSessions
	} else {
		var err error
		if e, err = s.resolve(ctx, str(args, "agent"), str(args, "target")); err != nil {
			return "", err
		}
	}
	if !slices.Contains(ManageActions, act) {
		return "", fmt.Errorf("action must be one of %s", strings.Join(ManageActions, ", "))
	}
	if strings.EqualFold(name, AllSessions) {
		if name = AllSessions; act != "take_over" && act != "give_back" {
			return "", errors.New("that is for one session at a time. Ask the user which")
		}
	}
	title := str(args, "title")
	if n, ok := args["minutes"].(float64); act == "snooze" { // else as long as it usually is
		if title = ""; ok {
			title = fmt.Sprint(int(n))
		}
	}
	defer s.invalidate()
	return s.Manage(ctx, e.Target, target.AgentRef{Namespace: e.Agent.Metadata.Namespace, Name: e.Agent.Metadata.Name}, name, act, title)
}

// Lookup returns a tool by name.
func (s *Set) Lookup(name string) (Tool, bool) {
	for _, t := range s.Tools() {
		if t.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

// --- handlers ---

func (s *Set) listTargets(ctx context.Context, _ map[string]any) (string, error) {
	type row struct {
		target.Ref
		Health *target.Health `json:"health,omitempty"`
		Error  string         `json:"error,omitempty"`
	}
	rows := make([]row, len(s.refs))
	var wg sync.WaitGroup
	for i, r := range s.refs {
		rows[i].Ref = r
		wg.Go(func() {
			t, err := s.target(ctx, r.Name)
			if err == nil {
				var h target.Health
				h, err = t.Health(ctx)
				rows[i].Health = &h
			}
			if err != nil {
				rows[i].Error = err.Error()
			}
		})
	}
	wg.Wait()
	return js(rows)
}

func (s *Set) listHosts(ctx context.Context, args map[string]any) (string, error) {
	type host struct {
		Name      string   `json:"name"`
		CPUs      int      `json:"cpus,omitempty"`
		MemoryGiB int      `json:"memoryGiB,omitempty"`
		Agents    []string `json:"agents"`
	}
	type row struct {
		Target string `json:"target"`
		Hosts  []host `json:"hosts"`
		Error  string `json:"error,omitempty"`
	}
	refs := s.refs
	if want := str(args, "target"); want != "" {
		refs = slices.DeleteFunc(slices.Clone(refs), func(r target.Ref) bool { return !strings.EqualFold(r.Name, want) })
		if len(refs) == 0 {
			return "", fmt.Errorf("no target named %q (known: %s)", want, strings.Join(s.targetNames(), ", "))
		}
	}
	idx, _ := s.agents(ctx, false)
	rows := make([]row, len(refs))
	var wg sync.WaitGroup
	for i, r := range refs {
		rows[i] = row{Target: r.Name, Hosts: []host{}}
		wg.Go(func() {
			t, err := s.target(ctx, r.Name)
			var hs []target.Host
			if err == nil {
				hs, err = t.Hosts(ctx)
			}
			if err != nil {
				rows[i].Error = err.Error()
				return
			}
			for _, h := range hs {
				x := host{Name: h.Name, CPUs: h.CPUs, MemoryGiB: h.MemoryGiB, Agents: []string{}}
				for _, e := range idx {
					if e.Target == r.Name && e.Agent.Status.Host == h.Name {
						x.Agents = append(x.Agents, agentName(e))
					}
				}
				rows[i].Hosts = append(rows[i].Hosts, x)
			}
		})
	}
	wg.Wait()
	return js(rows)
}

type AgentRow struct {
	// ID is what to pass as "agent": the plain name when it is unique, else target/namespace/name.
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Namespace string            `json:"namespace"`
	Target    string            `json:"target"`
	Role      string            `json:"role,omitempty"`
	Program   string            `json:"program"`
	Phase     v1.Phase          `json:"phase,omitempty"`
	Message   string            `json:"message,omitempty"` // why it isn't Ready, when it isn't
	Sessions  []v1.SessionBrief `json:"sessions,omitempty"`
	// Size is its CPUs, memory and disk, as far as they are set (list_agents only).
	Size string `json:"size,omitempty"`
	// Problem is what keeps the whole agent from working: nobody is signed in to its program.
	Problem string `json:"problem,omitempty"`
	// Titles of the sessions, by name, when the session service gave them (prompts only).
	Titles map[string]string `json:"titles,omitempty"`
	// Workspaces are its projects, session.DefaultWorkspace left out; In says which sessions are in one.
	Workspaces []string          `json:"workspaces,omitempty"`
	In         map[string]string `json:"sessionWorkspaces,omitempty"`
	// Waits are the sessions that stopped and need something from the user; any message goes on with them.
	Waits map[string]bool `json:"waiting,omitempty"`
	// Owners is who has a session of the user's own computer: desktop (Claude Desktop), terminal or shalom.
	Owners map[string]string `json:"owners,omitempty"`
}

func rows(idx []entry) []AgentRow {
	count := map[string]int{}
	for _, e := range idx {
		count[strings.ToLower(e.Agent.Metadata.Name)]++
	}
	out := make([]AgentRow, 0, len(idx))
	for _, e := range idx {
		r := row(e)
		r.ID = r.Name
		if count[strings.ToLower(r.Name)] > 1 {
			r.ID = r.Target + "/" + r.Namespace + "/" + r.Name
		}
		out = append(out, r)
	}
	return out
}

func row(e entry) AgentRow {
	a := e.Agent
	problem := ""
	if l := a.Status.Login; l != nil && (l.State == "missing" || l.State == "expired") {
		problem = signedOut(e)
	}
	return AgentRow{Problem: problem, Name: a.Metadata.Name, Namespace: a.Metadata.Namespace, Target: e.Target, Role: a.Metadata.Annotations[RoleAnnotation],
		Program: a.Spec.Program.Kind, Phase: a.Status.Phase, Message: a.Status.Message, Sessions: a.Status.Sessions}
}

// loginAsk starts what a session asks when its program must be signed in to (session/service.LoginAsk).
const loginAsk = "sign in:"

var programNames = map[string]string{"claude": "Claude Code", "grok": "Grok Build"}

func signedOut(e entry) string {
	p := programNames[e.Agent.Spec.Program.Kind]
	if p == "" {
		p = e.Agent.Spec.Program.Kind
	}
	return "Nobody is signed in to " + p + " there, so it can't work. The user has to press Sign in on the page of agent " + e.Agent.Metadata.Name + "."
}

// waitsForLogin says why a session can take no words now: they would go into its sign-in menu. "" when it can.
func waitsForLogin(ctx context.Context, e entry, c target.SessionClient, name string) string {
	ss, err := c.List(ctx)
	if err != nil {
		return ""
	}
	for _, x := range ss {
		if x.Name == name && x.State == string(v1.SessionNeedsYou) && strings.HasPrefix(x.Ask, loginAsk) {
			return signedOut(e)
		}
	}
	return ""
}

func (s *Set) listAgents(ctx context.Context, args map[string]any) (string, error) {
	idx, problems := s.agents(ctx, true)
	tgt, ns := str(args, "target"), str(args, "namespace")
	list, more := []AgentRow{}, s.detailsOf(ctx, idx)
	for i, r := range rows(idx) {
		r.Workspaces, r.In = more[key(idx[i])].names(), more[key(idx[i])].in
		r.Owners = more[key(idx[i])].owners
		r.Size = s.size(ctx, idx[i]).String()
		if (tgt == "" || r.Target == tgt) && (ns == "" || r.Namespace == ns) {
			list = append(list, r)
		}
	}
	out := map[string]any{"agents": list}
	if len(problems) > 0 {
		out["unreachable"] = problems
	}
	return js(out)
}

// AgentRows is the agent list for prompts and UIs, from the cached index, with what each agent's session
// service says of its sessions and workspaces.
func (s *Set) AgentRows(ctx context.Context) []AgentRow {
	idx, _ := s.agents(ctx, false)
	out := rows(idx)
	more := s.detailsOf(ctx, idx)
	for i := range out {
		d := more[key(idx[i])]
		out[i].Titles, out[i].Workspaces, out[i].In, out[i].Waits, out[i].Owners = d.titles, d.names(), d.in, d.waits, d.owners
		if out[i].Problem == "" {
			out[i].Problem = d.login
		}
	}
	return out
}

func (s *Set) waits(e entry, name string) string {
	if s.Waiting == nil {
		return ""
	}
	return s.Waiting(e.Target, target.AgentRef{Namespace: e.Agent.Metadata.Namespace, Name: e.Agent.Metadata.Name}, name)
}

func (d details) names() []string {
	var out []string
	for _, w := range d.work {
		if w.Name == session.DefaultWorkspace {
			continue
		}
		if w.State != "" {
			w.Name += " (" + w.State + ")"
		}
		out = append(out, w.Name)
	}
	return out
}

// detailsOf asks every session service, in parallel; one that does not answer is left out. Kept for
// IndexTTL.
func (s *Set) detailsOf(ctx context.Context, idx []entry) map[string]details {
	s.mu.Lock()
	cached, at := s.details, s.detailsAt
	s.mu.Unlock()
	if cached != nil && time.Since(at) <= s.IndexTTL {
		return cached
	}
	cached = map[string]details{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, e := range idx {
		wg.Go(func() {
			c, err := s.sessions(ctx, e)
			if err != nil {
				return
			}
			d := details{titles: map[string]string{}, in: map[string]string{}, waits: map[string]bool{}, owners: map[string]string{}}
			var both sync.WaitGroup
			both.Go(func() { d.work, _ = c.Workspaces(ctx) })
			ss, err := c.List(ctx)
			both.Wait()
			if err != nil {
				s.dropClient(e)
				return
			}
			for _, x := range ss {
				if x.Waiting != "" || s.waits(e, x.Name) != "" {
					d.waits[x.Name] = true
				}
				if x.State == string(v1.SessionNeedsYou) && strings.HasPrefix(x.Ask, loginAsk) {
					d.login = signedOut(e)
				}
				if x.Owner != "" {
					d.owners[x.Name] = x.Owner
				}
				if x.Title != "" {
					d.titles[x.Name] = x.Title
				}
				if x.Workspace != "" && x.Workspace != session.DefaultWorkspace {
					d.in[x.Name] = x.Workspace
				}
			}
			mu.Lock()
			cached[key(e)] = d
			mu.Unlock()
		})
	}
	wg.Wait()
	s.mu.Lock()
	s.details, s.detailsAt = cached, time.Now()
	s.mu.Unlock()
	return cached
}

func key(e entry) string {
	m := e.Agent.Metadata
	return e.Target + "/" + m.Namespace + "/" + m.Name
}

func (s *Set) listSessions(ctx context.Context, args map[string]any) (string, error) {
	return s.withSession(ctx, args, func(e entry, c target.SessionClient) (string, error) {
		ss, err := c.List(ctx)
		if err != nil {
			return "", err
		}
		return js(map[string]any{"agent": agentName(e), "sessions": ss})
	})
}

func (s *Set) sessionStatus(ctx context.Context, args map[string]any) (string, error) {
	name := str(args, "session")
	return s.withSession(ctx, args, func(e entry, c target.SessionClient) (string, error) {
		ss, err := c.List(ctx)
		if err != nil {
			return "", err
		}
		for _, x := range ss {
			if x.Name == name {
				did, _ := lastWords(ctx, c, name)
				state := StateWord(x.State)
				x.State = state
				if x.Waiting == "" {
					x.Waiting = s.waits(e, x.Name)
				}
				means := meaning[state]
				if strings.HasPrefix(x.Ask, loginAsk) {
					means = signedOut(e)
				}
				out := map[string]any{"agent": agentName(e), "session": x, "means": means, "lastSaid": did}
				if t, err := c.Chat(ctx, name); err == nil && x.State == "running" {
					for _, m := range t.Messages {
						if m.Role == session.RoleYou {
							out["workingOn"] = short(m.Text, 300)
						}
					}
					if len(t.Steps) > 0 {
						out["usingNow"] = short(strings.Join(t.Steps, "; "), 300)
					}
				}
				if _, here := c.(target.Here); here {
					out["whoHasIt"] = session.OwnerWords(x.Owner)
				}
				return js(out)
			}
		}
		return "", fmt.Errorf("agent %s has no session %q", agentName(e), name)
	})
}

func short(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + " …"
	}
	return s
}

// askFor is how long a side question may take.
const askFor = 2 * time.Minute

// askSession puts a side question to a session. One that can't be asked on the side gets it as a message.
func (s *Set) askSession(ctx context.Context, args map[string]any) (string, error) {
	q, name := str(args, "question"), str(args, "session")
	if q == "" {
		return "", errors.New("question is required")
	}
	return s.withSession(ctx, args, func(e entry, c target.SessionClient) (string, error) {
		a, ok := c.(target.Aside)
		if !ok {
			args["text"] = q
			return s.sendToSession(ctx, args)
		}
		if s.OnAside == nil {
			ctx, cancel := context.WithTimeout(ctx, askFor)
			defer cancel()
			return a.Aside(ctx, name, q)
		}
		m := e.Agent.Metadata
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), askFor)
			defer cancel()
			says, err := a.Aside(ctx, name, q)
			s.OnAside(e.Target, target.AgentRef{Namespace: m.Namespace, Name: m.Name}, name, says, err)
		}()
		return "Asking " + place(e, c, name) + ". Its work goes on.", nil
	})
}

// StateWord is how a state is said. A finished answer and a fresh session are the same to the user:
// ready for the next message.
func StateWord(state string) string {
	if state == "done" || state == "idle" {
		return "ready"
	}
	return state
}

var meaning = map[string]string{
	"ready":     "It has finished its last answer and waits for the next message. The session is still open and keeps its conversation.",
	"running":   "It is working on the last message.",
	"needs-you": "It waits for the user's yes or no to what it asks.",
	"asleep":    "It isn't open now. It can be read, and a message wakes it up.",
	"failed":    "Its program stopped with an error. A new message starts it again with the same conversation.",
}

// lastWords is the last thing the agent said in a session, cut to what a small model can use; ok is
// false when the program keeps no conversation.
func lastWords(ctx context.Context, c target.SessionClient, name string) (string, bool) {
	t, err := c.Chat(ctx, name)
	if err != nil || !t.Available {
		return "", false
	}
	for i := len(t.Messages) - 1; i >= 0; i-- {
		if m := t.Messages[i]; m.Role == session.RoleAgent {
			if r := []rune(m.Text); len(r) > 1500 {
				return string(r[:1500]) + " …", true
			}
			return m.Text, true
		}
	}
	return "", true
}

func (s *Set) readOutput(ctx context.Context, args map[string]any) (string, error) {
	n := num(args, "lines", 30)
	return s.withSession(ctx, args, func(e entry, c target.SessionClient) (string, error) {
		if said, ok := lastWords(ctx, c, str(args, "session")); ok {
			if said == "" {
				said = "(nothing yet)"
			}
			asked := ""
			if t, err := c.Chat(ctx, str(args, "session")); err == nil {
				for _, m := range t.Messages {
					if m.Role == session.RoleYou {
						asked = m.Text
					}
				}
			}
			if r := []rune(asked); len(r) > 300 {
				asked = string(r[:300]) + " …"
			}
			return fmt.Sprintf("%s/%s. The user's last message: %s\nThe agent's last words:\n%s", agentName(e), str(args, "session"), asked, said), nil
		}
		o, err := c.Output(ctx, str(args, "session"), n)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s/%s, last %d lines:\n%s", agentName(e), str(args, "session"), len(o.Lines), strings.Join(o.Lines, "\n")), nil
	})
}

func (s *Set) readPanes(ctx context.Context, args map[string]any) (string, error) {
	type paneRow struct {
		Agent  string `json:"agent"`
		Target string `json:"target"`
		session.Pane
	}
	var es []entry
	if str(args, "agent") != "" {
		e, err := s.resolve(ctx, str(args, "agent"), str(args, "target"))
		if err != nil {
			return "", err
		}
		es = []entry{e}
	} else {
		idx, _ := s.agents(ctx, false)
		for _, e := range idx {
			if t := str(args, "target"); t == "" || e.Target == t {
				es = append(es, e)
			}
		}
	}
	rows := make([][]paneRow, len(es))
	errs := make([]string, len(es))
	var wg sync.WaitGroup
	for i, e := range es {
		wg.Go(func() {
			c, err := s.sessions(ctx, e)
			if err == nil {
				var ps []session.Pane
				ps, err = c.Panes(ctx)
				for _, p := range ps {
					rows[i] = append(rows[i], paneRow{Agent: agentName(e), Target: e.Target, Pane: p})
				}
			}
			if err != nil {
				errs[i] = agentName(e) + ": " + err.Error()
				s.dropClient(e)
			}
		})
	}
	wg.Wait()
	out := []paneRow{}
	var problems []string
	for i := range es {
		out = append(out, rows[i]...)
		if errs[i] != "" {
			problems = append(problems, errs[i])
		}
	}
	res := map[string]any{"panes": out}
	if len(problems) > 0 {
		res["errors"] = problems
	}
	return js(res)
}

func (s *Set) showPane(ctx context.Context, args map[string]any) (string, error) {
	name := str(args, "session")
	return s.withSession(ctx, args, func(e entry, c target.SessionClient) (string, error) {
		ps, err := c.Panes(ctx)
		if err != nil {
			return "", err
		}
		for _, p := range ps {
			if p.Name == name {
				m := e.Agent.Metadata
				if s.OnShow != nil {
					s.OnShow(e.Target, target.AgentRef{Namespace: m.Namespace, Name: m.Name}, p)
				}
				return fmt.Sprintf("Showing %s: %s. %s", place(e, c, p.Name), p.State, p.Message), nil
			}
		}
		return "", fmt.Errorf("agent %s has no session %q", agentName(e), name)
	})
}

func (s *Set) showFile(ctx context.Context, args map[string]any) (string, error) {
	name := str(args, "session")
	return s.withSession(ctx, args, func(e entry, c target.SessionClient) (string, error) {
		t, err := c.Chat(ctx, name)
		if err != nil {
			return "", err
		}
		all, want := files.Find(t.Messages), str(args, "file")
		if ss, err := c.List(ctx); err == nil { // the page on its pane comes first
			for _, x := range ss {
				if x.Name == name && x.Page != nil {
					f := files.File{Path: x.Page.Path, Name: path.Base(x.Page.Path), Kind: "page", Listed: true}
					all = append([]files.File{f}, slices.DeleteFunc(all, func(o files.File) bool { return o.Path == f.Path })...)
				}
			}
		}
		f, ok := files.Pick(all, want)
		if !ok {
			return "", fmt.Errorf("%s/%s hasn't made a file to show", agentName(e), name)
		}
		m := e.Agent.Metadata
		if s.OnFile != nil {
			s.OnFile(e.Target, target.AgentRef{Namespace: m.Namespace, Name: m.Name}, name, f.Path)
			return "Here is " + f.Name + ".", nil
		}
		return fmt.Sprintf("%s is at %s in %s.", f.Name, f.Path, agentName(e)), nil
	})
}

func (s *Set) sendToSession(ctx context.Context, args map[string]any) (string, error) {
	text := str(args, "text")
	if text == "" {
		return "", errors.New("text is required")
	}
	return s.withSession(ctx, args, func(e entry, c target.SessionClient) (string, error) {
		if why := waitsForLogin(ctx, e, c, str(args, "session")); why != "" {
			return "Not sent. " + why, nil
		}
		text, err := s.carry(ctx, e, c, text)
		if err != nil {
			return "", err
		}
		if err := c.Send(ctx, str(args, "session"), text); err != nil {
			return "", err
		}
		return "Sent to " + place(e, c, str(args, "session")) + ".", nil
	})
}

// carry copies the pictures sent to Shalom that text names to where the agent runs, and has text name them there.
func (s *Set) carry(ctx context.Context, e entry, c target.SessionClient, text string) (string, error) {
	paths := pictures.In(text)
	if _, here := c.(target.Here); here || len(paths) == 0 {
		return text, nil
	}
	t, err := s.target(ctx, e.Target)
	if err != nil {
		return "", err
	}
	for i, p := range paths {
		data, _, err := pictures.Open(p)
		if err != nil {
			continue // there already, or gone
		}
		w, ok := t.(target.Writer)
		if !ok {
			return "", errors.New("pictures can't be sent to that agent")
		}
		if paths[i], err = w.WritePicture(ctx, target.AgentRef{Namespace: e.Agent.Metadata.Namespace, Name: e.Agent.Metadata.Name}, filepath.Base(p), data); err != nil {
			return "", err
		}
	}
	return pictures.Only(text, paths), nil
}

func (s *Set) startSession(ctx context.Context, args map[string]any) (string, error) {
	in := str(args, "workspace")
	if str(args, "agent") == "" {
		who, err := s.having(ctx, in, str(args, "target"))
		if err != nil {
			return "", err
		}
		args["agent"] = who // so whoever reads the call later knows where it went
	}
	return s.withSession(ctx, args, func(e entry, c target.SessionClient) (string, error) {
		if in != "" {
			ws, err := c.Workspaces(ctx)
			if err != nil {
				return "", err
			}
			var names []string
			found := ""
			for _, w := range ws {
				names = append(names, w.Name)
				if sameWork(w.Name, in) {
					found = w.Name
				}
			}
			if st, ok := c.(target.Starter); found == "" && ok && st.Starts() {
				found = in // any folder of the user's computer will do
			}
			if found == "" {
				return "", fmt.Errorf("nothing was started: agent %s has no workspace %q (it has %s). Tell the user, or add it with add_workspace if they asked for that", agentName(e), in, strings.Join(names, ", "))
			}
			in = found
		}
		prompt, err := s.carry(ctx, e, c, str(args, "prompt"))
		if err != nil {
			return "", err
		}
		x, err := c.Start(ctx, session.StartRequest{Name: str(args, "session"), Prompt: prompt, Workspace: in})
		if err != nil {
			return "", err
		}
		s.invalidate()
		where := agentName(e)
		if x.Workspace != "" {
			where += ", workspace " + x.Workspace
		}
		return fmt.Sprintf("Started session %s in %s (%s).", x.Name, where, x.State), nil
	})
}

// having is the one agent with a workspace.
func (s *Set) having(ctx context.Context, name, tgt string) (string, error) {
	if name == "" {
		return "", errors.New("say the agent, or the workspace")
	}
	idx, _ := s.agents(ctx, false)
	more := s.detailsOf(ctx, idx)
	var hits, all []string
	for i, r := range rows(idx) {
		if tgt != "" && r.Target != tgt {
			continue
		}
		for _, w := range more[key(idx[i])].work {
			if sameWork(w.Name, name) && w.Name != session.DefaultWorkspace {
				hits = append(hits, r.ID)
			}
		}
		all = append(all, r.ID)
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return "", fmt.Errorf("nothing was started: no agent has a workspace %q. Ask the user which agent (%s) should have it", name, strings.Join(all, ", "))
	}
	return "", fmt.Errorf("nothing was started: %s each have a workspace %q. Ask the user which one they mean", strings.Join(hits, " and "), name)
}

// sameWork: a name is heard, not read: "ask shalom poc" is ask-shalom-poc.
func sameWork(a, b string) bool {
	flat := strings.NewReplacer("-", "", "_", "", ".", "", " ", "")
	return strings.EqualFold(flat.Replace(a), flat.Replace(b))
}

func (s *Set) addWorkspace(ctx context.Context, args map[string]any) (string, error) {
	req := session.WorkspaceRequest{Name: strings.Join(strings.Fields(str(args, "name")), "-"), Repo: str(args, "repo")}
	return s.withSession(ctx, args, func(e entry, c target.SessionClient) (string, error) {
		w, err := c.AddWorkspace(ctx, req)
		if err != nil {
			return "", err
		}
		s.invalidate()
		switch w.State {
		case session.WorkspaceFailed:
			return "", fmt.Errorf("workspace %s on %s could not be cloned: %s", w.Name, agentName(e), w.Message)
		case session.WorkspaceCloning:
			return fmt.Sprintf("Cloning %s on %s; a session can start in it once that is done.", w.Name, agentName(e)), nil
		}
		return fmt.Sprintf("Added workspace %s on %s.", w.Name, agentName(e)), nil
	})
}

func (s *Set) answer(ctx context.Context, args map[string]any) (string, error) {
	approve, ok := args["approve"].(bool)
	if !ok {
		return "", errors.New("approve must be true or false")
	}
	return s.withSession(ctx, args, func(e entry, c target.SessionClient) (string, error) {
		if why := waitsForLogin(ctx, e, c, str(args, "session")); why != "" {
			return why, nil
		}
		if err := c.Answer(ctx, str(args, "session"), approve); err != nil {
			return "", err
		}
		word := "Approved"
		if !approve {
			word = "Declined"
		}
		return word + " for " + place(e, c, str(args, "session")) + ".", nil
	})
}

func (s *Set) stopSession(ctx context.Context, args map[string]any) (string, error) {
	return s.withSession(ctx, args, func(e entry, c target.SessionClient) (string, error) {
		if err := c.Stop(ctx, str(args, "session")); err != nil {
			return "", err
		}
		s.invalidate()
		return fmt.Sprintf("Stopped session %s in %s.", str(args, "session"), agentName(e)), nil
	})
}

func (s *Set) createAgent(ctx context.Context, args map[string]any) (string, error) {
	tgt, size, host := str(args, "target"), sizeArg(args), str(args, "host")
	if tgt == "" && len(s.refs) == 1 {
		tgt = s.refs[0].Name
	}
	if tgt == "" || size == (v1.Size{}) && args["useDefaults"] != true {
		return "", s.askSize(ctx, tgt, size, args["useDefaults"] == true)
	}
	t, err := s.target(ctx, tgt)
	if err != nil {
		return "", err
	}
	if host != "" {
		if host, err = pickHost(ctx, t, host); err != nil {
			return "", err
		}
	}
	a := v1.Agent{APIVersion: v1.APIVersion, Kind: v1.Kind,
		Metadata: v1.ObjectMeta{Name: str(args, "name"), Namespace: str(args, "namespace")},
		Spec:     v1.AgentSpec{Program: v1.ProgramSpec{Kind: str(args, "program")}}}
	if r := str(args, "role"); r != "" {
		a.Metadata.Annotations = map[string]string{RoleAnnotation: r}
	}
	m, auto := str(args, "model"), args["autoApprove"] == true
	switch a.Spec.Program.Kind {
	case "claude":
		if m != "" || auto {
			a.Spec.Program.Claude = &v1.ClaudeOptions{Model: m}
			if auto {
				a.Spec.Program.Claude.PermissionMode = "bypassPermissions"
			}
		}
	case "grok":
		if m != "" || auto {
			a.Spec.Program.Grok = &v1.GrokOptions{Model: m, AutoApprove: auto}
		}
	}
	if u := str(args, "repo"); u != "" {
		r := v1.Repo{URL: u}
		if err := r.Validate(); err != nil {
			return "", err
		}
		a.Spec.Workspace = &v1.Workspace{Repos: []v1.Repo{r}}
	}
	if err := a.Spec.SetSize(size); err != nil {
		return "", err
	}
	if host != "" {
		a.Spec.Placement = &v1.Placement{Host: host}
	}
	got, err := t.CreateAgent(ctx, a)
	if err != nil {
		return "", err
	}
	s.invalidate()
	phase := string(got.Status.Phase)
	if phase == "" {
		phase = "starting" // the controller hasn't seen it yet
	}
	where := tgt
	if host != "" {
		where += ", host " + host
	}
	with := ""
	if z := size.Or(t.DefaultSize()).String(); z != "" {
		with = " with " + z
	}
	return fmt.Sprintf("Created agent %s/%s on %s%s (%s).", got.Metadata.Namespace, got.Metadata.Name, where, with, phase), nil
}

// askSize is what to ask the user before an agent is made, with what there is to choose from.
func (s *Set) askSize(ctx context.Context, tgt string, size v1.Size, defaults bool) error {
	var ask, facts []string
	if tgt == "" {
		ask = append(ask, "which target")
	}
	if size == (v1.Size{}) && !defaults {
		ask = append(ask, "whether to go with the defaults (say them: CPUs, memory, the disk's starting size, and that the platform picks the host) or change anything")
	}
	for _, r := range s.refs {
		if tgt != "" && r.Name != tgt {
			continue
		}
		t, err := s.target(ctx, r.Name)
		if err != nil {
			facts = append(facts, "target "+r.Name+" doesn't answer")
			continue
		}
		f, z := "target "+r.Name+": default ", t.DefaultSize()
		f += z.String()
		if z.CPU == "" && z.Memory == "" {
			f += " and no CPU or memory limit"
		}
		if hs, err := t.Hosts(ctx); err == nil {
			var names []string
			for _, h := range hs {
				names = append(names, fmt.Sprintf("%s (%d CPUs, %d GiB)", h.Name, h.CPUs, h.MemoryGiB))
			}
			f += "; hosts " + strings.Join(names, ", ")
		}
		facts = append(facts, f)
	}
	if len(facts) == 0 {
		return fmt.Errorf("no target named %q (known: %s)", tgt, strings.Join(s.targetNames(), ", "))
	}
	return fmt.Errorf("nothing was created yet. Ask the user, in one or two short sentences: %s. Facts: %s. Then call create_agent again with all they said", strings.Join(ask, ", and "), strings.Join(facts, ". "))
}

// pickHost finds the host the user means: "w2" is personal-w2.
func pickHost(ctx context.Context, t target.Target, want string) (string, error) {
	hs, err := t.Hosts(ctx)
	if err != nil {
		return "", err
	}
	var names, like []string
	for _, h := range hs {
		if strings.EqualFold(h.Name, want) {
			return h.Name, nil
		}
		names = append(names, h.Name)
		if strings.HasSuffix(strings.ToLower(h.Name), "-"+strings.ToLower(want)) {
			like = append(like, h.Name)
		}
	}
	if len(like) == 1 {
		return like[0], nil
	}
	return "", fmt.Errorf("no host %q (there are: %s)", want, strings.Join(names, ", "))
}

// size is what an agent has, its target's defaults included.
func (s *Set) size(ctx context.Context, e entry) v1.Size {
	z := e.Agent.Spec.Size()
	if t, err := s.target(ctx, e.Target); err == nil {
		z = z.Or(t.DefaultSize())
	}
	return z
}

func (s *Set) resizeAgent(ctx context.Context, args map[string]any) (string, error) {
	want, err := sizeArg(args).Clean()
	if err != nil {
		return "", err
	}
	if want == (v1.Size{}) {
		return "", errors.New("say the cpu, memory or disk it should have")
	}
	e, err := s.resolve(ctx, str(args, "agent"), str(args, "target"))
	if err != nil {
		return "", err
	}
	if now := s.size(ctx, e); want.Or(now) == now {
		return fmt.Sprintf("%s already has %s.", agentName(e), now), nil
	}
	if args["interrupt"] != true {
		c, err := s.sessions(ctx, e)
		if err == nil {
			ss, err := c.List(ctx)
			if err != nil {
				s.dropClient(e)
			}
			var busy []string
			for _, x := range ss {
				if x.State == string(v1.SessionRunning) {
					busy = append(busy, x.Name)
				}
			}
			if len(busy) > 0 {
				return "", fmt.Errorf("%s is working in %s right now, and a new size restarts it. Ask the user whether to interrupt it", agentName(e), strings.Join(busy, ", "))
			}
		}
	}
	t, err := s.target(ctx, e.Target)
	if err != nil {
		return "", err
	}
	m := e.Agent.Metadata
	if err := t.Resize(ctx, target.AgentRef{Namespace: m.Namespace, Name: m.Name}, want); err != nil {
		return "", err
	}
	s.dropClient(e)
	s.invalidate()
	return fmt.Sprintf("%s is restarting with %s. It keeps its files, conversations and sign-in.", agentName(e), want.Or(s.size(ctx, e))), nil
}

// sizeArg reads cpu, memory and disk; a model may give a number for a string.
func sizeArg(args map[string]any) v1.Size {
	get := func(k string) string {
		if n, ok := args[k].(float64); ok {
			return strconv.FormatFloat(n, 'f', -1, 64)
		}
		return str(args, k)
	}
	return v1.Size{CPU: get("cpu"), Memory: get("memory"), Disk: get("disk")}
}

func (s *Set) deleteAgent(ctx context.Context, args map[string]any) (string, error) {
	e, err := s.resolve(ctx, str(args, "agent"), str(args, "target"))
	if err != nil {
		return "", err
	}
	t, err := s.target(ctx, e.Target)
	if err != nil {
		return "", err
	}
	m := e.Agent.Metadata
	s.dropClient(e)
	if err := t.DeleteAgent(ctx, target.AgentRef{Namespace: m.Namespace, Name: m.Name}); err != nil {
		return "", err
	}
	s.invalidate()
	return fmt.Sprintf("Deleted agent %s/%s on %s.", m.Namespace, m.Name, e.Target), nil
}

// --- helpers ---

func prop(typ, desc string) map[string]any { return map[string]any{"type": typ, "description": desc} }

func obj(props map[string]any, required ...string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	o := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		r := make([]any, len(required))
		for i, x := range required {
			r[i] = x
		}
		o["required"] = r
	}
	return o
}

func str(args map[string]any, k string) string {
	v, _ := args[k].(string)
	return strings.TrimSpace(v)
}

func num(args map[string]any, k string, def int) int {
	switch v := args[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	}
	return def
}

func js(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}
