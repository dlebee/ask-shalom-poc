package backend

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom/background"
	"github.com/dlebee/ask-shalom-poc/target"
	"github.com/dlebee/ask-shalom-poc/target/local"
)

// fleet holds the open targets for the refs in the settings. Agents and sessions are read live from
// each target; it only remembers which agents it saw last, to say where something went.
type fleet struct {
	open target.Opener
	mu   sync.Mutex
	tgts map[string]target.Target // by ref name
	seen []AgentView
	work map[string]knownWork // by target/namespace/agent
	used map[string]time.Time // when a session was last seen at work, by target/namespace/agent/session
}

// knownWork are an agent's workspaces, asked for less often than its sessions.
type knownWork struct {
	list []session.Workspace
	at   time.Time
}

const workspacesFor = 15 * time.Second

func newFleet(open target.Opener) *fleet {
	return &fleet{open: open, tgts: map[string]target.Target{}, work: map[string]knownWork{}, used: map[string]time.Time{}}
}

func (f *fleet) get(ctx context.Context, ref target.Ref) (target.Target, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.tgts[ref.Name]; ok && t.Ref() == ref {
		return t, nil
	}
	t, err := f.open(ctx, ref)
	if err != nil {
		return nil, err
	}
	f.tgts[ref.Name] = t
	return t, nil
}

func (f *fleet) forget(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.tgts, name)
}

// AgentView is one agent as the UI and Shalom's tools see it.
type AgentView struct {
	Target       string        `json:"target"`
	Namespace    string        `json:"namespace"`
	Name         string        `json:"name"`
	Program      string        `json:"program"`
	ProgramLabel string        `json:"programLabel"`
	Phase        string        `json:"phase"`
	Host         string        `json:"host,omitempty"`
	Message      string        `json:"message,omitempty"`
	Login        string        `json:"login,omitempty"` // valid, missing, expired, unknown
	Size         v1.Size       `json:"size"`            // the target's defaults included
	Sessions     []SessionView `json:"sessions"`
	Error        string        `json:"error,omitempty"`
	// Workspaces are the folders its sessions work in, session.DefaultWorkspace first.
	Workspaces []session.Workspace `json:"workspaces,omitempty"`
	// Computer: this is a computer of the owner's, and its sessions are their own. What is said in
	// one is read when the owner opens it or asks, and its last answer by the background model (waits.go); nothing can be created or changed on it.
	Computer bool `json:"computer,omitempty"`
	// Starts: sessions can be started all the same, and what they do stopped.
	Starts bool `json:"starts,omitempty"`
	// Counts: there are statistics of its sessions.
	Counts bool `json:"counts,omitempty"`
}

func isComputer(ref target.Ref) bool { return ref.Platform == local.Platform }

type SessionView struct {
	Context *session.Context `json:"context,omitempty"`
	Model   string           `json:"model,omitempty"`
	Asks    string           `json:"asks,omitempty"`   // how much it asks, where that can be changed: session.AsksNever and so on
	CanAsk  []string         `json:"canAsk,omitempty"` // the choices in that; empty: all
	// Remote is session.RemoteOn or RemoteOff where it can be within reach of the user's other computers.
	Remote    string `json:"remote,omitempty"`
	RemoteWhy string `json:"remoteWhy,omitempty"`
	Name      string `json:"name"`
	// Workspace is the folder it works in, by its name there.
	Workspace string `json:"workspace,omitempty"`
	// Parent is the session it was forked or started from.
	Parent   string           `json:"parent,omitempty"`
	From     string           `json:"from,omitempty"`    // when that is a fork itself: the closest one; Parent is the first
	WaitsOn  []string         `json:"waitsOn,omitempty"` // the ones it stopped to wait for
	Helpers  []session.Helper `json:"helpers,omitempty"` // its sub-agents at work
	State    string           `json:"state"`
	Title    string           `json:"title,omitempty"`
	Unseen   bool             `json:"unseen,omitempty"`  // it finished, and the user has not looked at its answer yet
	Waiting  string           `json:"waiting,omitempty"` // what it needs since it stopped; any message goes on with it
	Active   int64            `json:"active"`            // when it was last used, ms since 1970; now while it works or needs you
	Ask      string           `json:"ask,omitempty"`
	AskThere bool             `json:"askThere,omitempty"`
	Handover string           `json:"handover,omitempty"` // session.CanHandOver or HandedOver
	Owner    string           `json:"owner,omitempty"`    // who has it, on the owner's computer: session.InDesktop, InTerminal, InShalom, or nobody
	Console  bool             `json:"console,omitempty"`  // it is open in its console in the app (Backend.Console)
	Archived bool             `json:"archived,omitempty"` // put away here; the menu keeps it apart
	Done     bool             `json:"done,omitempty"`     // the user is done with it for now; nothing happened in it since
	Snoozed  int64            `json:"snoozed,omitempty"`  // the user put it off until then, ms
	answered int64            // when it finished, if nothing was said since; ms
	seen     int64            // when the user had it open in its own program; ms
	own      bool             // Doing is what the agent itself wrote on its pane
	judged   bool             // that program has said whether it waits
	// Doing is what it is at, as the background model tells it from what it said and printed (progress.go).
	Doing    *background.Progress `json:"doing,omitempty"`
	Page     *session.Page        `json:"page,omitempty"`     // on its pane
	Worktree bool                 `json:"worktree,omitempty"` // it works in a git worktree, which may go when it is archived
}

func (f *fleet) agents(ctx context.Context, refs []target.Ref) []AgentView {
	var (
		mu  sync.Mutex
		out []AgentView
		wg  sync.WaitGroup
	)
	for _, ref := range refs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			views := f.agentsOn(ctx, ref)
			mu.Lock()
			out = append(out, views...)
			mu.Unlock()
		}()
	}
	wg.Wait()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Target != out[j].Target {
			return out[i].Target < out[j].Target
		}
		return out[i].Name < out[j].Name
	})
	f.mu.Lock()
	f.seen = out
	f.mu.Unlock()
	return out
}

// known is find among the agents seen last, without asking the targets.
func (f *fleet) known(id string) (AgentView, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := matching(f.seen, id)
	if len(m) != 1 {
		return AgentView{}, false
	}
	return m[0], true
}

// matching are the agents that "name", "namespace/name" or "target/namespace/name" can mean.
func matching(agents []AgentView, id string) (matches []AgentView) {
	parts := strings.Split(id, "/")
	for _, a := range agents {
		switch len(parts) {
		case 1:
			if a.Name == parts[0] {
				matches = append(matches, a)
			}
		case 2:
			if a.Namespace == parts[0] && a.Name == parts[1] {
				matches = append(matches, a)
			}
		case 3:
			if a.Target == parts[0] && a.Namespace == parts[1] && a.Name == parts[2] {
				matches = append(matches, a)
			}
		}
	}
	return matches
}

func (f *fleet) agentsOn(ctx context.Context, ref target.Ref) []AgentView {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	t, err := f.get(ctx, ref)
	if err != nil {
		return nil
	}
	list, err := t.ListAgents(ctx, "")
	if err != nil {
		return nil
	}
	out := make([]AgentView, 0, len(list))
	for _, a := range list {
		v := AgentView{
			Target: ref.Name, Namespace: a.Metadata.Namespace, Name: a.Metadata.Name,
			Program: a.Spec.Program.Kind, ProgramLabel: ProgramLabel(a.Spec.Program.Kind),
			Phase: string(a.Status.Phase), Host: a.Status.Host, Message: a.Status.Message,
			Computer: isComputer(ref),
			Size:     a.Spec.Size().Or(t.DefaultSize()),
		}
		if a.Status.Login != nil {
			v.Login = a.Status.Login.State
		}
		if sc, err := t.Sessions(ctx, target.AgentRef{Namespace: v.Namespace, Name: v.Name}); err == nil {
			if s, ok := sc.(target.Starter); ok {
				v.Starts = s.Starts()
			}
			if s, ok := sc.(target.Counter); ok {
				v.Counts = s.Counts()
			}
			var both sync.WaitGroup
			both.Go(func() { v.Workspaces = f.workspaces(ctx, v, sc) })
			ss, err := sc.List(ctx)
			both.Wait()
			sc.Close()
			if err == nil {
				for _, s := range ss {
					v.Sessions = append(v.Sessions, SessionView{Name: s.Name, Workspace: s.Workspace, Parent: s.Parent, From: s.From, WaitsOn: s.WaitsOn, Helpers: s.Helpers, State: s.State, Title: s.Title, Active: f.lastUsed(v, s), Waiting: s.Waiting, Ask: s.Ask, AskThere: s.AskThere, Handover: s.Handover, Owner: s.Owner, Console: s.Console, Worktree: s.Worktree, Context: s.Context, Model: s.Model, Asks: s.Asks, CanAsk: s.CanAsk, Remote: s.Remote, RemoteWhy: s.RemoteWhy, answered: ms(s.Answered), seen: ms(s.Seen), judged: s.Judged, Page: s.Page})
					v.Sessions[len(v.Sessions)-1].itself(s)
				}
			} else {
				v.Error = err.Error()
			}
		} else {
			for _, s := range a.Status.Sessions {
				v.Sessions = append(v.Sessions, SessionView{Name: s.Name, State: string(s.State)})
			}
		}
		out = append(out, v)
	}
	return out
}

// workspaces are an agent's, from the last time unless that is a while ago or a clone was going on. One that
// doesn't answer keeps what it had.
func (f *fleet) workspaces(ctx context.Context, a AgentView, sc target.SessionClient) []session.Workspace {
	key := a.Target + "/" + a.Namespace + "/" + a.Name
	f.mu.Lock()
	had := f.work[key]
	f.mu.Unlock()
	cloning := slices.ContainsFunc(had.list, func(w session.Workspace) bool { return w.State == session.WorkspaceCloning })
	if !cloning && time.Since(had.at) < workspacesFor {
		return had.list
	}
	if list, err := sc.Workspaces(ctx); err == nil {
		had.list = list
	}
	had.at = time.Now()
	f.mu.Lock()
	f.work[key] = had
	f.mu.Unlock()
	return had.list
}

// lastUsed is when a session was last at work: now, by what its agent knows, or by when this app last saw it at work.
func (f *fleet) lastUsed(a AgentView, s session.Session) int64 {
	key := a.Target + "/" + a.Namespace + "/" + a.Name + "/" + s.Name
	f.mu.Lock()
	defer f.mu.Unlock()
	if s.State == string(v1.SessionRunning) || s.State == string(v1.SessionNeedsYou) {
		f.used[key] = time.Now()
	}
	at := f.used[key]
	for _, t := range []time.Time{s.Active, s.Started} {
		if t.After(at) {
			at = t
		}
	}
	if at.IsZero() {
		return 0
	}
	return at.UnixMilli()
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// forgetWorkspaces has them asked for again.
func (f *fleet) forgetWorkspaces() {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.work)
}

// find resolves an agent by "name", "namespace/name" or "target/namespace/name".
func (f *fleet) find(ctx context.Context, refs []target.Ref, id string) (AgentView, target.Target, error) {
	matches := matching(f.agents(ctx, refs), id)
	if len(matches) == 0 {
		return AgentView{}, nil, fmt.Errorf("no agent %q", id)
	}
	if len(matches) > 1 {
		return AgentView{}, nil, fmt.Errorf("%q is on more than one target; say target/namespace/name", id)
	}
	a := matches[0]
	for _, r := range refs {
		if r.Name == a.Target {
			t, err := f.get(ctx, r)
			return a, t, err
		}
	}
	return AgentView{}, nil, fmt.Errorf("target %q is gone", a.Target)
}

func refOf(a AgentView) target.AgentRef { return target.AgentRef{Namespace: a.Namespace, Name: a.Name} }
