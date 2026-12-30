package backend

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/dlebee/ask-shalom-poc/app/internal/usage"
	"github.com/dlebee/ask-shalom-poc/app/internal/vault"
	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/target"
)

// Wiring is the one switch between fake and real data. The UI only ever talks to Backend, and
// Backend only to these interfaces, so swapping a fake for a real implementation changes nothing
// above this line.
type Wiring struct {
	ClaudeDir string // where the owner's Claude keeps its own; Ask Shalom Link goes there
	Mode      string // fake, demo, real
	Open      target.Opener
	Discover  Discoverer
	Model     shalom.Model
	Memory    shalom.Memory
	Voice     shalom.Voice
	Live      shalom.LiveCaller // nil: none
	Vault     VaultKeeper       // nil: none
	Programs  func() []ProgramChoice
	// Choices are what Shalom's model can be now; NewModel makes one, and a function that releases it.
	Choices  func(ctx context.Context) []session.Model
	NewModel func(session.ModelPick) (shalom.Model, func(), error)
	// Ollama sets where local models run; with check, it has to answer.
	Ollama func(ctx context.Context, addr string, check bool) error
	// Background is the model for small jobs about what sessions said (shalom/background): the one picked for them, else
	// one on this machine. nil: none.
	Background func(pick, shaloms session.ModelPick) (shalom.Model, error)
	// Usage is how much of the user's plans is used. nil: not told.
	Usage func(ctx context.Context) []usage.Account
	// Elsewhere: the user isn't at this computer, or is talking to somebody through it. nil: never.
	Elsewhere func(onCall bool) bool
	// Door is the folder where sessions of this computer find the script for a terminal in the app (package door); empty: none.
	Door string
	// Front brings the app before the user.
	Front func()
}

// VaultKeeper is credential-vault.
type VaultKeeper interface {
	State(ctx context.Context) vault.State
	Open(ctx context.Context, name, reason string) error
}

// ConfigFile is a kvo config or kubeconfig and the contexts in it.
type ConfigFile struct {
	Path     string   `json:"path"`
	Platform string   `json:"platform"`
	Contexts []string `json:"contexts"`
	Error    string   `json:"error,omitempty"`
}

type Discoverer interface {
	Known() []ConfigFile                  // the usual files on this machine
	Read(path string) (ConfigFile, error) // a file the user picked
}

type ProgramChoice struct {
	Kind      string `json:"kind"`
	Label     string `json:"label"`
	Available bool   `json:"available"`
}

// ProgramLabel is how a program kind is shown.
func ProgramLabel(kind string) string {
	switch strings.ToLower(kind) {
	case "claude":
		return "Claude Code"
	case "grok":
		return "Grok Build"
	}
	return kind
}

// RegisteredPrograms lists what the program registry knows (filled by program/* packages).
func RegisteredPrograms() []ProgramChoice {
	kinds := program.Kinds()
	sort.Strings(kinds)
	out := make([]ProgramChoice, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, ProgramChoice{Kind: k, Label: ProgramLabel(k), Available: true})
	}
	return out
}

// FileDiscoverer reads real config files: kubeconfigs and kvo configs both list contexts by name.
type FileDiscoverer struct{}

func (FileDiscoverer) Known() []ConfigFile {
	home, _ := os.UserHomeDir()
	paths := []string{filepath.Join(home, ".kevaso", "config.yaml"), filepath.Join(home, ".kube", "config")}
	// $KVO_CONFIG and $KUBECONFIG name the files kvo and kubectl use instead (KUBECONFIG may list
	// several).
	if p := os.Getenv("KVO_CONFIG"); p != "" {
		paths = append([]string{p}, paths...)
	}
	paths = append(paths, filepath.SplitList(os.Getenv("KUBECONFIG"))...)
	var out []ConfigFile
	seen := map[string]bool{}
	for _, p := range paths {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		if _, err := os.Stat(p); err != nil {
			continue
		}
		f, err := FileDiscoverer{}.Read(p)
		if err != nil {
			f = ConfigFile{Path: p, Error: err.Error()}
		}
		out = append(out, f)
	}
	return out
}

// Read tells the two formats apart by their contexts: a kubeconfig lists them
// (contexts: [{name: ...}], kind: Config); kvo's config (Kevaso core/internal/kvoconfig) maps
// context name to its server and credentials (contexts: {name: {server: ...}}).
func (FileDiscoverer) Read(path string) (ConfigFile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return ConfigFile{}, err
	}
	var doc struct {
		Kind     string    `yaml:"kind"`
		Contexts yaml.Node `yaml:"contexts"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return ConfigFile{}, err
	}
	f := ConfigFile{Path: tildePath(path)}
	switch doc.Contexts.Kind {
	case yaml.MappingNode:
		f.Platform = "kevaso"
		for i := 0; i+1 < len(doc.Contexts.Content); i += 2 {
			f.Contexts = append(f.Contexts, doc.Contexts.Content[i].Value)
		}
		sort.Strings(f.Contexts)
	case yaml.SequenceNode:
		f.Platform = "kubernetes"
		var list []struct {
			Name string `yaml:"name"`
		}
		if err := doc.Contexts.Decode(&list); err != nil {
			return ConfigFile{}, err
		}
		for _, c := range list {
			f.Contexts = append(f.Contexts, c.Name)
		}
	default:
		if doc.Kind == "Config" {
			f.Platform = "kubernetes"
			break
		}
		return ConfigFile{}, fmt.Errorf("%s: neither a kvo config nor a kubeconfig (no contexts)", path)
	}
	return f, nil
}

func tildePath(p string) string {
	home, _ := os.UserHomeDir()
	if home != "" && strings.HasPrefix(p, home+string(os.PathSeparator)) {
		return "~" + p[len(home):]
	}
	return p
}
