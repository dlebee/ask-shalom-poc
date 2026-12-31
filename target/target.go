// Package target is the one interface between Ask Shalom and a platform. Nothing outside a
// target's implementation may assume Kevaso or Kubernetes. Kevaso is the first implementation.
package target

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
)

// Ref is how a client points at a target: a config file and a context in it, as kubectl and kvo do.
// That is all a client stores; everything else is read live from the target.
type Ref struct {
	Name     string `json:"name"`
	Platform string `json:"platform"` // "kevaso", "kubernetes"
	Config   string `json:"config"`   // path to the kvo config or kubeconfig
	Context  string `json:"context"`
}

type Health struct {
	Reachable           bool   `json:"reachable"`
	DefinitionInstalled bool   `json:"definitionInstalled"`
	ControllerState     string `json:"controllerState"` // missing, healthy, degraded
	Message             string `json:"message,omitempty"`
	Version             string `json:"version,omitempty"`
}

type Host struct {
	Name   string            `json:"name"`
	Labels map[string]string `json:"labels,omitempty"`
	// What it offers agents in all, used or not; 0 is not known.
	CPUs      int `json:"cpus,omitempty"`
	MemoryGiB int `json:"memoryGiB,omitempty"`
}

type AgentRef struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

type Target interface {
	Ref() Ref
	Health(ctx context.Context) (Health, error)

	// InstallDefinition installs the Agent definition (cluster-wide) and the controller in
	// v1.SystemNamespace. Idempotent.
	InstallDefinition(ctx context.Context) error
	Hosts(ctx context.Context) ([]Host, error)

	ListAgents(ctx context.Context, namespace string) ([]v1.Agent, error) // "" = all namespaces
	GetAgent(ctx context.Context, ref AgentRef) (v1.Agent, error)
	CreateAgent(ctx context.Context, a v1.Agent) (v1.Agent, error) // refuses v1.SystemNamespace; no namespace means v1.AgentsNamespace, made if it is missing
	DeleteAgent(ctx context.Context, ref AgentRef) error           // and its workload

	// DefaultSize is what an agent that names no size gets; an empty field is no limit.
	DefaultSize() v1.Size
	// Resize changes the fields size has. The agent starts again, its running sessions too; its
	// workspace, conversations and login stay. A disk only grows, where the target's storage allows it.
	Resize(ctx context.Context, ref AgentRef, size v1.Size) error

	// SetLogin saves a login the owner made in the app as a secret that belongs to the agent, and
	// the platform hands it to the agent. key is program.LoginDelivery.Key.
	SetLogin(ctx context.Context, ref AgentRef, key string, login []byte) error

	// ReadFile copies one file out of the agent, up to limit bytes, with the platform's own exec (what
	// kubectl cp and kvo cp use).
	ReadFile(ctx context.Context, ref AgentRef, path string, limit int) ([]byte, error)

	// Sessions reaches the agent's session service through the platform.
	Sessions(ctx context.Context, ref AgentRef) (SessionClient, error)
}

// SessionClient is the session service of one agent, reached through its target.
type SessionClient interface {
	List(ctx context.Context) ([]session.Session, error)
	Start(ctx context.Context, req session.StartRequest) (session.Session, error)
	Send(ctx context.Context, name, text string) error
	Output(ctx context.Context, name string, lines int) (session.Output, error)
	Chat(ctx context.Context, name string) (session.Chat, error)
	Answer(ctx context.Context, name string, approve bool) error
	// Stop ends a session (its tmux session is killed).
	Stop(ctx context.Context, name string) error
	Panes(ctx context.Context) ([]session.Pane, error)
	// Models are what the agent's program can run; SetModel changes one session's, for good.
	Models(ctx context.Context) ([]session.Model, error)
	SetModel(ctx context.Context, name string, pick session.ModelPick) error
	// Workspaces are the folders its sessions work in, session.DefaultWorkspace first. AddWorkspace returns
	// at once: a clone goes on, and its state says how. An agent that can't have any has only the first,
	// and adding one is ErrNoWorkspaces.
	Workspaces(ctx context.Context) ([]session.Workspace, error)
	AddWorkspace(ctx context.Context, req session.WorkspaceRequest) (session.Workspace, error)
	Close() error
}

// ConsoleError is Stop's answer for a session that works in its console: that belongs to whoever opened it (Consoler), who can
// press Esc there.
type ConsoleError struct {
	Name string
	PID  int
}

func (e *ConsoleError) Error() string { return e.Name + " is in its console: press Esc there" }

// Handler is a SessionClient whose sessions can stop with something for the user to do (session.Session.Waiting).
// Handled says it was done, outside the session: it no longer waits until it stops with something new.
type Handler interface {
	Handled(ctx context.Context, name string) error
}

// Archiver is a SessionClient of a program that has an archive of its own. Archive returns what Unarchive needs to
// bring the session back, or ErrArchiveHere for one that the program can't archive.
type Archiver interface {
	Archive(ctx context.Context, name string) (id string, err error)
	Unarchive(ctx context.Context, id string) error
}

// Allower is a SessionClient of a program that stops some things by itself (session.Blocked). Allow adds the rules
// that let one through from now on, on the user's own press only, and returns them.
type Allower interface {
	Allow(ctx context.Context, name, message string, alike bool) (rules []string, err error)
}

// Asker is a SessionClient whose sessions can ask more or less before they do something: session.AsksNever and so on.
type Asker interface {
	SetAsks(ctx context.Context, name, asks string) error
}

// Remoter is a SessionClient whose sessions can be within reach of the user's other computers, and find sessions there.
type Remoter interface {
	SetRemote(ctx context.Context, name string, on bool) error
}

// Window is a SessionClient of a program with a window of its own on this computer. Open shows a session there.
type Window interface {
	Open(ctx context.Context, name string) error
}

// Consoler is a SessionClient whose program has a console of its own. Console opens it with start, which runs a command in a
// folder in a terminal and returns its process, unless it is open already; it returns that process.
type Consoler interface {
	Console(ctx context.Context, name string, start func(dir, command string) (int, error)) (int, error)
}

// Handover is a SessionClient that can get a session from the program it is open in, when the user agrees there, and
// give it back.
type Handover interface {
	TakeOver(ctx context.Context, name string) error
	GiveBack(ctx context.Context, name string) error
}

// Later is a SessionClient whose sessions can be given a message for when they are done with what they are doing. Send
// is for right away: a session at work gets it at its next step.
type Later interface {
	SendLater(ctx context.Context, name, text string) error
	// SendNow has it read one of those at its next step after all.
	SendNow(ctx context.Context, name, text string) error
}

// Aside is a SessionClient that can ask a session something without its knowing: it answers from its conversation so far,
// does nothing, and goes on as if it was never asked.
type Aside interface {
	Aside(ctx context.Context, name, question string) (string, error)
}

// Paner is a SessionClient that can be told what a session wrote on its pane. id is what its program calls the session.
type Paner interface {
	SetPane(ctx context.Context, id string, news session.PaneNews) error
}

// Forker is a SessionClient whose sessions can start forks of themselves. id is what its program calls the session; it returns the
// name of the fork.
type Forker interface {
	Fork(ctx context.Context, id, name, task string) (string, error)
}

// Renamer is a SessionClient whose sessions can get another name. It returns the one they are called by from then on.
type Renamer interface {
	Rename(ctx context.Context, name, to string) (string, error)
}

// Folders is a SessionClient whose sessions work in folders of this computer. Folder is a session's.
type Folders interface {
	Folder(ctx context.Context, name string) (string, error)
}

// Counter is a SessionClient that can tell what was used, by session and day, also of sessions that are no longer listed.
// The first time can take a while: progress hears how far it is, and may be nil. Later it should only read what is new.
//
// Only Claude Code's is there so far. What the others keep, for whoever adds them:
//   - Codex (ChatGPT): ~/.codex/sessions/YYYY/MM/DD/rollout-*.jsonl. Its token_count events have totals of the session so
//     far, by input, cached input, output and reasoning, so a day is a difference of two; turn_context has the model and
//     folder.
//   - Grok Build: "grok usage <session>" gives the totals of a session, by its documentation. What its files have by day
//     is to be looked at once it is signed in.
//   - Cursor: chats are in SQLite files, and no numbers of tokens were found on this computer. Messages, tools and times
//     could be counted.
type Counter interface {
	Counts() bool
	Stats(ctx context.Context, progress func(done, total int)) ([]session.Stats, error)
}

// Starter is a SessionClient of the owner's computer where sessions can also be started, and what they do stopped.
type Starter interface{ Starts() bool }

// ErrArchiveHere: whoever shows the session can only stop showing it.
var ErrArchiveHere = errors.New("its program has no archive")

// Opener builds a Target from a Ref; each platform registers one.
type Opener func(ctx context.Context, ref Ref) (Target, error)

var openers = map[string]Opener{}

func Register(platform string, o Opener) { openers[platform] = o }

func Open(ctx context.Context, ref Ref) (Target, error) {
	o, ok := openers[ref.Platform]
	if !ok {
		return nil, &UnknownPlatformError{Platform: ref.Platform}
	}
	return o(ctx, ref)
}

// Path is where a Ref's config file is: "~/" is the home folder, as config files are shown and saved.
func Path(config string) string {
	if rest, ok := strings.CutPrefix(config, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return config
}

type UnknownPlatformError struct{ Platform string }

func (e *UnknownPlatformError) Error() string { return "unknown target platform: " + e.Platform }
