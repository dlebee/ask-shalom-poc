// Package v1 holds the Agent resource, the same on every platform: a Kevaso KindDefinition and a
// Kubernetes CRD, both generated from these types, group askshalom.ai, version v1.
package v1

import "time"

const (
	Group      = "askshalom.ai"
	Version    = "v1"
	APIVersion = Group + "/" + Version
	Kind       = "Agent"
	Plural     = "agents"

	// SystemNamespace holds what Ask Shalom installs on a target (its controller). Never agents.
	SystemNamespace = "ask-shalom"

	// AgentsNamespace is where agents go unless told otherwise. It is made with the first one.
	AgentsNamespace = "ask-shalom-agents"

	// LabelAgent is set on every workload an Agent owns, so any client finds it on the target alone.
	LabelAgent = "askshalom.ai/agent"
)

type Agent struct {
	APIVersion string      `json:"apiVersion"`
	Kind       string      `json:"kind"`
	Metadata   ObjectMeta  `json:"metadata"`
	Spec       AgentSpec   `json:"spec"`
	Status     AgentStatus `json:"status,omitempty"`
}

type ObjectMeta struct {
	Name        string            `json:"name"`
	Namespace   string            `json:"namespace,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
	// ResourceVersion is the target's, passed back on updates; opaque.
	ResourceVersion string `json:"resourceVersion,omitempty"`
}

// AgentSpec: what every agent has in common, plus one program section.
type AgentSpec struct {
	Program ProgramSpec `json:"program"`
	// Placement is optional on every platform: by host name or by labels. Empty: the target places it.
	Placement *Placement `json:"placement,omitempty"`
	// Workspace is the agent's persistent disk (sessions, repos, the program's login). Optional size.
	Workspace *Workspace `json:"workspace,omitempty"`
	// Resources are the agent's CPU and memory; what is empty is the target's default. Changing them
	// starts the agent again, with its workspace.
	Resources *Resources `json:"resources,omitempty"`
	// Secrets the agent may use, by reference only. How they're delivered is the target's business
	// (Kevaso proxy/broker/file, Kubernetes sidecar proxy or mounted Secret).
	Secrets []SecretRef `json:"secrets,omitempty"`
	// RemoteControl asks the program to make its sessions continuable from other devices
	// (Claude Code Remote Control, Grok Build /remote) where it can.
	RemoteControl bool `json:"remoteControl,omitempty"`
}

// ProgramSpec names one program and carries only that program's options.
type ProgramSpec struct {
	// Kind is open on purpose: "claude", "grok" today; new programs add a value, not a schema change.
	Kind   string         `json:"kind"`
	Claude *ClaudeOptions `json:"claude,omitempty"`
	Grok   *GrokOptions   `json:"grok,omitempty"`
	// Options for programs this version doesn't know yet; kept as-is.
	Other map[string]any `json:"other,omitempty"`
}

type ClaudeOptions struct {
	Model          string `json:"model,omitempty"`          // e.g. claude-sonnet-5-5, or opus[1m] for the big window
	Effort         string `json:"effort,omitempty"`         // low, medium, high, ...
	PermissionMode string `json:"permissionMode,omitempty"` // default, acceptEdits, plan, ...
}

type GrokOptions struct {
	Model  string `json:"model,omitempty"`  // e.g. grok-4.7, or grok-4.7[context=500k] for a bigger window
	Effort string `json:"effort,omitempty"` // low, medium, high, ...
	// AutoApprove runs the agent's commands without asking (grok --always-approve), except the ones
	// Grok's own deny rules block. Off by default.
	AutoApprove bool `json:"autoApprove,omitempty"`
}

type Placement struct {
	Host     string            `json:"host,omitempty"`
	Selector map[string]string `json:"selector,omitempty"`
}

type Resources struct {
	CPU    string `json:"cpu,omitempty"`    // e.g. 2, 500m
	Memory string `json:"memory,omitempty"` // e.g. 4Gi
}

type Workspace struct {
	Size string `json:"size,omitempty"` // e.g. 20Gi
	// Repos are cloned into the workspace when the agent starts, if not there yet. Public https
	// URLs for now; private repos wait on a "git" secret.
	Repos []Repo `json:"repos,omitempty"`
}

type Repo struct {
	URL    string `json:"url"`
	Branch string `json:"branch,omitempty"` // default: the repo's default branch
	// Path is the folder under the workspace; default: the repo's name.
	Path string `json:"path,omitempty"`
}

type SecretRef struct {
	Name string `json:"name"`
	Key  string `json:"key,omitempty"`
	// Use says what it's for, so the target can pick the safest delivery: "api-key:<host>", "git", "env:<NAME>".
	Use string `json:"use,omitempty"`
}

type AgentStatus struct {
	Phase    Phase          `json:"phase,omitempty"`
	Message  string         `json:"message,omitempty"`
	Workload *WorkloadRef   `json:"workload,omitempty"`
	Host     string         `json:"host,omitempty"`
	Login    *LoginStatus   `json:"login,omitempty"`
	Sessions []SessionBrief `json:"sessions,omitempty"`
	Updated  *time.Time     `json:"updated,omitempty"`
}

type Phase string

const (
	PhasePending Phase = "Pending"
	PhaseReady   Phase = "Ready"
	PhaseFailed  Phase = "Failed"
)

type WorkloadRef struct {
	Kind string `json:"kind"` // Silo, SiloSet, StatefulSet
	Name string `json:"name"`
}

type LoginStatus struct {
	State   string     `json:"state"` // valid, missing, expired, unknown
	Checked *time.Time `json:"checked,omitempty"`
}

type SessionBrief struct {
	Name  string       `json:"name"`
	State SessionState `json:"state"`
}

type SessionState string

const (
	SessionRunning  SessionState = "running"
	SessionIdle     SessionState = "idle"
	SessionNeedsYou SessionState = "needs-you"
	SessionDone     SessionState = "done"
	SessionFailed   SessionState = "failed"
)

// LoginSecret is the name of the secret that holds an agent's login, in the agent's namespace.
func LoginSecret(agent string) string { return agent + "-login" }
