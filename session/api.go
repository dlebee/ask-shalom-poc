// Package session is the contract of the session service that runs inside every agent: a Kevaso
// silo daemon, or the Ask Shalom sidecar on Kubernetes. It listens on localhost in the agent only;
// clients reach it through the target (Kevaso exec/relay, kubectl port-forward). Sessions are tmux
// sessions of the agent's program, so they survive every client going away.
package session

import "time"

// Default port on localhost inside the agent.
const Port = 7717

// HTTP routes, all JSON.
const (
	RouteSessions   = "/v1/sessions"               // GET list, POST start {name, prompt}
	RouteSession    = "/v1/sessions/{name}"        // GET one, DELETE stop
	RouteSend       = "/v1/sessions/{name}/send"   // POST {text}
	RouteOutput     = "/v1/sessions/{name}/output" // GET ?lines=N: recent screen text
	RouteChat       = "/v1/sessions/{name}/chat"   // GET: the conversation
	RouteAnswer     = "/v1/sessions/{name}/answer" // POST {approve bool}: a needs-you prompt
	RouteModel      = "/v1/sessions/{name}/model"  // POST ModelPick: go on with another model
	RouteModels     = "/v1/models"                 // GET: what the program can run
	RouteWorkspaces = "/v1/workspaces"             // GET list, POST add WorkspaceRequest
	RoutePanes      = "/v1/panes"                  // GET: current panes (one per session)
	RouteHealth     = "/v1/health"                 // GET: service + program login state

	// RouteStatus is the one route also served on the status listener (StatusPort), which the
	// platform opens to its controller only: login state and session names and states, nothing a
	// session says. Controllers copy it into Agent.status.
	RouteStatus = "/v1/status"
)

// StatusPort is where the status listener answers on the agent's own address (Kubernetes: the pod
// IP; Kevaso: the silo's boot port, open to the controller silo only).
const StatusPort = 7719

// Files on the agent's disk. The login: LoginDir is where a target mounts it, read-only (Kubernetes: the Secret
// "<agent>-login"). The others are under the program's home.
const (
	LoginDir  = "/run/ask-shalom-login"
	LoginEnv  = ".config/ask-shalom/login.env"
	LoginMark = ".config/ask-shalom/login.sha256"

	// SessionsFile is where the sessions are written down, so they outlive a restart of the agent.
	SessionsFile = ".config/ask-shalom/sessions.json"
)

// What Session.Handover says: Ask Shalom can ask for the session, or has it.
const (
	CanHandOver = "can"
	HandedOver  = "here"
)

// What Session.Owner says: who has the session now, on the owner's computer. InCodex is the ChatGPT app or its command.
const (
	InDesktop  = "desktop"
	InTerminal = "terminal"
	InShalom   = "shalom"
	InCodex    = "codex"
	InOther    = "other" // another program on it, like an editor
)

// OwnerWords says that in a sentence, for a session on the owner's computer.
func OwnerWords(owner string) string {
	switch owner {
	case InDesktop:
		return "Claude Desktop has this session: it is open there."
	case InTerminal:
		return "Claude Code in a terminal has this session: it is open there."
	case InOther:
		return "Another program on this computer has this session: it is open there."
	case InShalom:
		return "Ask Shalom has this session, not Claude Desktop."
	case InCodex:
		return "ChatGPT has this session: it is open there, in its app or in a terminal."
	}
	return "Nobody has this session open: not Ask Shalom, and not Claude Desktop."
}

const (
	RemoteOn  = "on"
	RemoteOff = "off"
)

// How much a session asks, by Claude Code's names.
const (
	AsksNever    = "auto"        // the program itself looks at what it is about to do, and stops what seems dangerous
	AsksCommands = "acceptEdits" // it changes files freely
	AsksAlways   = "manual"
	AsksAsSet    = "settings" // as the owner's settings for the program say
)

type Session struct {
	Name string `json:"name"`
	// Workspace is the Name of the workspace it works in; "" is DefaultWorkspace.
	Workspace string `json:"workspace,omitempty"`
	// Parent is the Name of the session it was forked or started from, when that one is listed too.
	Parent string `json:"parent,omitempty"`
	// From is the one it was directly forked from, when that is itself a fork: Parent is then the first of them all.
	From string `json:"from,omitempty"`
	// WaitsOn are the sessions, of any workspace, that it stopped to wait for.
	WaitsOn []string `json:"waitsOn,omitempty"`
	// Helpers are the sub-agents at work for it now. They are part of it, not sessions: nobody can write to them.
	Helpers []Helper  `json:"helpers,omitempty"`
	State   string    `json:"state"` // api/v1 SessionState values
	Title   string    `json:"title,omitempty"`
	Started time.Time `json:"started"`
	// Active is when something was last said in it, when known.
	Active time.Time `json:"active,omitzero"`
	// Ask is set when State is needs-you: what the program is asking.
	Ask string `json:"ask,omitempty"`
	// AskThere: it can only be answered in the program itself, not through Ask Shalom.
	AskThere bool `json:"askThere,omitempty"`
	// Handover, for one that is open in a program of the owner's: CanHandOver or HandedOver.
	Handover string `json:"handover,omitempty"`
	// Owner is who has it, on the owner's computer: InDesktop, InTerminal or InShalom. Empty when nobody has it open.
	Owner string `json:"owner,omitempty"`
	// Console: it is open in its console in the app now.
	Console bool `json:"console,omitempty"`
	// Worktree: it works in a git worktree of its workspace, on the owner's computer.
	Worktree bool `json:"worktree,omitempty"`
	// Waiting is what it needs from the user since it stopped, in few words. Unlike with State needs-you nothing
	// is held up in it: any message goes on with it.
	Waiting string `json:"waiting,omitempty"`
	// On the owner's computer: Answered is when it gave its last answer, if nothing was said since and that was for the
	// user; Seen is when the user last had it open in its own program. Judged: that program has said whether it waits.
	Answered time.Time `json:"answered,omitzero"`
	Seen     time.Time `json:"seen,omitzero"`
	Judged   bool      `json:"judged,omitempty"`
	// Asks is how much it asks before it does something, where that can be changed: AsksNever and so on, another mode of the
	// program's, or AsksAsSet.
	Asks string `json:"asks,omitempty"`
	// CanAsk are the choices its program has in that; empty: all.
	CanAsk []string `json:"canAsk,omitempty"`
	// Remote, where that can be chosen: whether it is to be within reach of the user's other computers, RemoteOn or RemoteOff;
	// RemoteWhy is why it wasn't the last time.
	Remote    string `json:"remote,omitempty"`
	RemoteWhy string `json:"remoteWhy,omitempty"`
	// Context is how full the model's context is, when known.
	Context *Context `json:"context,omitempty"`
	// Model is the one in use, as the program names it, e.g. "Grok 4.7 (high)".
	Model string `json:"model,omitempty"`
	// Note is the status line the agent wrote on its pane (shalom-pane), and how far it says it is.
	Note     string `json:"note,omitempty"`
	Progress *int   `json:"progress,omitempty"` // percent
	// Count is the same as a count, when it said that.
	Count *Count `json:"count,omitempty"`
	// Page is the HTML file the agent has put on its pane (shalom-pane --page).
	Page *Page `json:"page,omitempty"`
}

// Helper is a sub-agent that a session gave a task to.
type Helper struct {
	ID   string `json:"id"`
	Task string `json:"task"` // in few words
}

// Workspace is a folder that sessions work in, usually a project: on an agent, or on a computer whose own
// sessions Ask Shalom shows. One place has several, and two sessions in the same one share its files.
type Workspace struct {
	Name string `json:"name"` // one of its kind in its place; the folder's name, where that is free
	Path string `json:"path"`
	// Repo is the git remote it was cloned from, without credentials; empty: a plain folder, or not known.
	Repo string `json:"repo,omitempty"`
	// State is WorkspaceCloning or WorkspaceFailed while there is nothing to work in; "" is ready.
	State   string `json:"state,omitempty"`
	Message string `json:"message,omitempty"` // why it failed
}

const (
	WorkspaceCloning = "cloning"
	WorkspaceFailed  = "failed"
)

// Asleep is the State of a session on the owner's computer that nobody has open. A message wakes it.
const Asleep = "asleep"

// DefaultWorkspace is the folder sessions were started in before there were workspaces.
const DefaultWorkspace = "home"

// WorkspaceRequest adds a workspace: a clone of Repo (public https), or an empty folder.
type WorkspaceRequest struct {
	Name   string `json:"name,omitempty"` // empty: the repo's
	Repo   string `json:"repo,omitempty"`
	Branch string `json:"branch,omitempty"`
}

// Count is how many of how many.
type Count struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// PaneNews is what a session writes on its pane: a status line with how far it is, or its page. "" takes the page away.
type PaneNews struct {
	Note    string  `json:"note,omitempty"`
	Percent *int    `json:"percent,omitempty"`
	Count   *Count  `json:"count,omitempty"`
	Page    *string `json:"page,omitempty"` // then the rest doesn't count
}

// Page is a file on the agent's disk. Version changes whenever the file does; "" while it isn't there.
type Page struct {
	Path    string `json:"path"`
	Version string `json:"version,omitempty"`
}

// Model is one a program can run. Windows and Efforts are the choices it has; none: nothing to choose.
type Model struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Default bool     `json:"default,omitempty"`
	Windows []Window `json:"windows,omitempty"`
	Efforts []string `json:"efforts,omitempty"`
	Is      string   `json:"is,omitempty"`    // the very model behind a name such as opus
	Older   bool     `json:"older,omitempty"` // a newer one of its kind is listed too
	Group   string   `json:"group,omitempty"` // the software that runs it, in a list of several
}

// Window is a context size. The first of a model is what it takes by itself.
type Window struct {
	Size   string `json:"size"`             // as the program takes it, e.g. 500k
	Costly bool   `json:"costly,omitempty"` // uses more of the owner's plan
}

// ModelPick chooses a model; an empty Window or Effort is the model's own.
type ModelPick struct {
	Model  string `json:"model"`
	Window string `json:"window,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// Context is in tokens; Max is 0 when only the use is known.
type Context struct {
	Used int `json:"used"`
	Max  int `json:"max,omitempty"`
}

type StartRequest struct {
	Name   string `json:"name"`
	Prompt string `json:"prompt,omitempty"`
	// Workspace is where it works; "" is DefaultWorkspace.
	Workspace string `json:"workspace,omitempty"`
	// Pick is this session's model; nil: the agent's.
	Pick *ModelPick `json:"pick,omitempty"`
}

type SendRequest struct {
	Text string `json:"text"`
}

type AnswerRequest struct {
	Approve bool `json:"approve"`
}

type Output struct {
	Lines []string `json:"lines"`
}

// Chat is a session's conversation. Where it comes from (a program's record, a structured engine) is
// the service's business; what the session is doing and asks is in Session.
type Chat struct {
	// Steps are the tools at work right now ("Bash: go build ./..."), with more of a command than its message has. When
	// none is, those used last, unless something was said since. Only for sessions of this computer.
	Steps []string `json:"steps,omitempty"`
	// Plan is the list of steps it made for itself; Printed the end of what its last command printed. Both are for telling
	// how far it is, and only there for sessions of this computer.
	Plan    *Plan  `json:"-"`
	Printed string `json:"-"`
	// Available is false when this session has no conversation to show, only its terminal.
	Available bool      `json:"available"`
	Messages  []Message `json:"messages"`
	// Sent are messages on their way: the program has them, but not in its conversation yet.
	Sent []Sent `json:"sent,omitempty"`
}

// Plan is how many steps of it are done, and the one at work.
type Plan struct {
	Done, Total int
	Now         string
}

// Sent is one of those. Later: it was meant for when the session is done with what it is doing.
type Sent struct {
	Text  string `json:"text"`
	Later bool   `json:"later,omitempty"`
}

// Suggestion is where a session stands and what the user could answer, by a small model on the user's machine.
type Suggestion struct {
	Status  string   `json:"status,omitempty"`
	Replies []string `json:"replies,omitempty"`
}

type Message struct {
	ID   string `json:"id"`   // stable while the session lives; a message keeps it as its text grows
	Role string `json:"role"` // you, agent, tool, note, blocked
	Text string `json:"text"` // Markdown for agent; one line saying what was used for tool
	// At is when it was said (RFC 3339), Took the milliseconds from what the agent was asked to this.
	// Both are left out when the program doesn't file them.
	At   string `json:"at,omitempty"`
	Took int64  `json:"took,omitempty"`
	// Blocked is what was stopped, for RoleBlocked.
	Blocked *Blocked `json:"blocked,omitempty"`
}

// Blocked is something the agent wanted to do and its program stopped by itself, without asking the user.
type Blocked struct {
	Tool    string `json:"tool"`
	Command string `json:"command,omitempty"`
	Reason  string `json:"reason,omitempty"` // as the program names it
	// The rules that would let it through from now on: only this, or any like it. Without either, it can't be
	// allowed from outside.
	Only    []string `json:"only,omitempty"`
	Alike   []string `json:"alike,omitempty"`
	Allowed bool     `json:"allowed,omitempty"` // by now
}

const (
	RoleYou     = "you"
	RoleAgent   = "agent"
	RoleTool    = "tool"
	RoleNote    = "note" // told to the agent by the program around it, neither you nor the agent said it
	RoleBlocked = "blocked"
)

// Pane follows Kevaso's status pane shape, so Kevaso silos push it natively and the sidecar serves
// the same thing on Kubernetes.
type Pane struct {
	Name     string `json:"name"` // the session name
	State    string `json:"state"`
	Title    string `json:"title"`
	Message  string `json:"message,omitempty"` // what it asks, else its note
	Progress *int   `json:"progress,omitempty"`
}

type Health struct {
	OK      bool   `json:"ok"`
	Program string `json:"program"`
	Login   string `json:"login"` // valid, missing, expired, unknown
}

// Status is what a controller reads from RouteStatus.
type Status struct {
	Program  string        `json:"program"`
	Login    string        `json:"login"`
	Sessions []BriefStatus `json:"sessions"`
}

type BriefStatus struct {
	Name  string `json:"name"`
	State string `json:"state"`
}
