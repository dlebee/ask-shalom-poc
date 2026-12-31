package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom/router"
	"github.com/dlebee/ask-shalom-poc/shalom/tools"
	"github.com/dlebee/ask-shalom-poc/target"
)

// The assistant is Shalom inside the app: shalom/router with the same tools the MCP server offers.

// ChatEntry is one line of the conversation as the UI shows it.
type ChatEntry struct {
	ID    string   `json:"id"`
	Role  string   `json:"role"` // you, shalom
	Text  string   `json:"text"`
	Route *Route   `json:"route,omitempty"`
	Also  []Route  `json:"also,omitempty"` // the others, when it was several things at once
	Ask   *AskView `json:"ask,omitempty"`
	Time  string   `json:"time"`
	// Timing is how long an answer took, part by part.
	Timing *Timing `json:"timing,omitempty"`
}

// Timing in milliseconds; 0 is a part that wasn't there or isn't known.
type Timing struct {
	Heard int64 `json:"heard,omitempty"` // from when you stopped talking to having your words
	Live  bool  `json:"live,omitempty"`  // GPT heard you: working out what you want is in Heard
	Held  int64 `json:"held,omitempty"`  // on a call, your words shown before they went
	Route int64 `json:"route,omitempty"` // Shalom making up its mind, and passing it on
	// What Route is made of; the rest of it is the app's own.
	Look  int64 `json:"look,omitempty"`  // seeing which agents and sessions there are
	Think int64 `json:"think,omitempty"` // the model
	Pass  int64 `json:"pass,omitempty"`  // its tools: passing your words on, or looking something up
	Agent int64 `json:"agent,omitempty"` // the agent's own work
}

// Route is the "→ agent · session" tag: where Shalom sent something, or where it came from.
type Route struct {
	Dir       string `json:"dir"` // to, from
	Target    string `json:"target"`
	Namespace string `json:"namespace"`
	Agent     string `json:"agent"`
	Session   string `json:"session"`
}

type AskView struct {
	Route
	Question string `json:"question"`
	Answered string `json:"answered,omitempty"` // approved, declined
}

// PaneRef names the session shown in the live pane.
type PaneRef struct {
	Target    string `json:"target"`
	Namespace string `json:"namespace"`
	Agent     string `json:"agent"`
	Session   string `json:"session"`
}

// turnResult collects what a turn's tool calls did, for the chat entry and the live pane.
type turnResult struct {
	routes []Route
	ask    *AskView
	focus  *PaneRef
}

// router returns Shalom (shalom/router) over the targets in the settings, rebuilt when they change.
// Its tools are the MCP server's (shalom/tools), on the targets that the app has open.
func (b *Backend) router() *router.Router {
	refs := b.st.get().Targets
	b.mu.Lock()
	defer b.mu.Unlock()
	key := jsonOut(refs) + fmt.Sprintf("%p", b.model)
	if b.rt != nil && b.rtKey == key {
		return b.rt
	}
	if b.rt != nil {
		_ = b.rt.Tools.Close()
	}
	set := tools.New(refs)
	set.Open = b.fl.get // the same as the app's: a session that one of two is running would be asleep for the other, and be started twice
	set.OnShow = func(tgt string, a target.AgentRef, p session.Pane) {
		b.shown = &PaneRef{Target: tgt, Namespace: a.Namespace, Agent: a.Name, Session: p.Name}
		b.SetCurrent(*b.shown)
		b.emit(EventOpen, *b.shown)
	}
	set.Manage = func(_ context.Context, tgt string, a target.AgentRef, name, act, title string) (string, error) {
		return b.manage(PaneRef{Target: tgt, Namespace: a.Namespace, Agent: a.Name, Session: name}, act, title)
	}
	set.SetModel = func(_ context.Context, tgt string, a target.AgentRef, name, model, effort string) (string, error) {
		return b.switchModel(PaneRef{Target: tgt, Namespace: a.Namespace, Agent: a.Name, Session: name}, model, effort)
	}
	set.SetScreen = b.setScreen
	set.ShowApp = b.w.ShowApp
	set.SetReminder = b.setReminder
	set.Waiting = func(tgt string, a target.AgentRef, name string) string {
		return b.waitsFor(PaneRef{Target: tgt, Namespace: a.Namespace, Agent: a.Name, Session: name})
	}
	set.OnAside = func(tgt string, a target.AgentRef, name, says string, err error) {
		p := PaneRef{Target: tgt, Namespace: a.Namespace, Agent: a.Name, Session: name}
		aloud := b.called(p) + " says: " + session.Aloud(says)
		if err != nil {
			says = "It gave no answer: " + err.Error()
			aloud = b.called(p) + " gave no answer."
		}
		b.emit(EventChat, b.entry("shalom", says, &Route{Dir: "from", Target: p.Target, Namespace: p.Namespace, Agent: p.Agent, Session: p.Session}, nil))
		b.tell(paneKey(p), aloud)
	}
	if x := b.VoiceExtras(); len(x.Speakers) > 0 {
		set.SetVoice = b.setVoice
		for _, n := range x.Speakers {
			set.Speakers = append(set.Speakers, n.ID)
		}
	}
	set.OnFile = func(tgt string, a target.AgentRef, name, path string) {
		p := PaneRef{Target: tgt, Namespace: a.Namespace, Agent: a.Name, Session: name}
		b.setFocus(p)
		b.emit(EventFile, FileAt{PaneRef: p, Path: path})
	}
	b.rt, b.rtKey = router.New(b.model, set, b.w.Memory), key
	b.rt.Warm()
	b.rt.Named = b.meant
	b.rt.Current = func() (string, string, bool) { // what the top bar shows
		f := b.Current()
		if f == nil {
			return "", "", false
		}
		return f.Target + "/" + f.Namespace + "/" + f.Agent, f.Session, true
	}
	return b.rt
}

// runTurn asks Shalom, then reads its steps for the chat's "→ agent · session" tag, the live pane
// and, when the session it touched needs you, the approve/decline card.
func (b *Backend) runTurn(ctx context.Context, text string, tm *Timing) (ChatEntry, error) {
	r := b.router()
	b.mu.Lock()
	b.asked = text
	b.mu.Unlock()
	rep, err := r.Ask(ctx, text)
	if err != nil {
		return ChatEntry{}, err
	}
	if rep.Tokens > 0 {
		b.mu.Lock()
		b.tokens = rep.Tokens
		b.mu.Unlock()
		b.emit(EventContext, b.ShalomContext())
	}
	tm.Look = rep.Prep.Milliseconds()
	for _, st := range rep.Steps {
		tm.Think += st.ModelTime.Milliseconds()
		tm.Pass += st.ToolTime.Milliseconds()
	}
	var res turnResult
	refs := b.st.get().Targets
	for _, st := range rep.Steps {
		if st.Error != "" || st.Tool == "" {
			continue
		}
		if st.Tool == "add_workspace" {
			b.fl.forgetWorkspaces()
		}
		switch st.Tool {
		case "send_to_session", "start_session", "answer", "show_pane", "show_file", "session_status", "read_output", "ask_session":
		default:
			continue
		}
		// Where it went is known already: asking every target again would only keep you waiting. What a session
		// asks right now is not.
		sent := strings.HasPrefix(st.Result, "Sent to ") || strings.HasPrefix(st.Result, "Started session ")
		a, known := b.fl.known(argOf(st.Args, "agent"))
		if !sent || !known {
			var err error
			if a, _, err = b.fl.find(ctx, refs, argOf(st.Args, "agent")); err != nil {
				continue
			}
		}
		name := argOf(st.Args, "session")
		if st.Tool == "send_to_session" || st.Tool == "start_session" || st.Tool == "ask_session" && sent {
			defer func() {
				b.working(PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: name}, st.Done)
			}()
		}
		if st.Tool == "start_session" {
			if m := startedRE.FindStringSubmatch(st.Result); m != nil {
				name = m[1]
			}
		}
		if sent {
			b.turnedTo(PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: name})
		}
		route := &Route{Dir: "to", Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: name}
		if st.Tool == "show_pane" || st.Tool == "show_file" || st.Tool == "session_status" || st.Tool == "read_output" || st.Tool == "ask_session" && !sent {
			route.Dir = "from"
		}
		if route.Dir == "from" && name != "" {
			b.Seen(PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: name}) // the user heard or sees how it stands
		}
		if !slices.Contains(res.routes, *route) {
			res.routes = append(res.routes, *route)
		}
		res.focus = &PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: name}
		for _, s := range a.Sessions {
			if s.Name == name && s.State == "needs-you" && !s.AskThere && st.Tool != "answer" && !sent {
				r := *route
				r.Dir = "from"
				res.ask = &AskView{Route: r, Question: s.Ask}
			}
		}
	}
	b.mu.Lock()
	if b.shown != nil {
		res.focus, b.shown = b.shown, nil
	}
	b.mu.Unlock()
	if res.focus != nil {
		b.setFocus(*res.focus)
	}
	to := func(r Route) bool { return r.Dir == "to" }
	if slices.ContainsFunc(res.routes, to) { // what it looked at on the way doesn't matter then
		res.routes = slices.DeleteFunc(res.routes, func(r Route) bool { return !to(r) })
	}
	// The user goes on about the one session this was about: where it went, else the one they named (Shalom may know the
	// answer without looking), else the only one it looked at.
	away := slices.ContainsFunc(rep.Steps, func(st router.Step) bool {
		return st.Tool == "manage_session" && slices.Contains([]string{"archive", "done", "snooze", "give_back"}, argOf(st.Args, "action"))
	})
	if p := b.named(text); p != nil && !away && !slices.ContainsFunc(res.routes, to) {
		b.turnedTo(*p)
	} else if len(res.routes) == 1 {
		r := res.routes[0]
		b.turnedTo(PaneRef{Target: r.Target, Namespace: r.Namespace, Agent: r.Agent, Session: r.Session})
	}
	if len(res.routes) == 0 {
		return b.entry("shalom", rep.Text, nil, res.ask), nil
	}
	e := b.entry("shalom", rep.Text, &res.routes[0], res.ask)
	if e.Also = res.routes[1:]; len(e.Also) > 0 {
		b.mu.Lock()
		for i := range b.chat {
			if b.chat[i].ID == e.ID {
				b.chat[i].Also = e.Also
			}
		}
		b.mu.Unlock()
	}
	return e, nil
}

var startedRE = regexp.MustCompile(`^Started session (\S+) in`)

func argOf(a map[string]any, k string) string {
	switch v := a[k].(type) {
	case string:
		return v
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

func jsonOut(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (b *Backend) entry(role, text string, r *Route, a *AskView) ChatEntry {
	b.mu.Lock()
	b.seq++
	e := ChatEntry{ID: fmt.Sprintf("m%d", b.seq), Role: role, Text: text, Route: r, Ask: a, Time: time.Now().Format(time.RFC3339)}
	b.chat = append(b.chat, e)
	b.mu.Unlock()
	return e
}
