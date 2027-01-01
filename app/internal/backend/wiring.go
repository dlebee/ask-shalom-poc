package backend

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unsafe"

	"gopkg.in/yaml.v3"

	"github.com/dlebee/ask-shalom-poc/app/internal/usage"
	"github.com/dlebee/ask-shalom-poc/app/internal/vault"
	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/target"
	"github.com/dlebee/ask-shalom-poc/target/local/openmodels"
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
	// Servers are where OpenCode's open models run. nil: none can be added.
	Servers *openmodels.Servers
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
	// ShowApp brings a program of this computer to the front, by what the user calls it (package desktop). nil: it can't.
	ShowApp func(name string, start bool) (string, error)
	// Window is the app's native window, for the pages of the browser. nil: there is none.
	Window func() unsafe.Pointer
	// CallsFile is where the length of calls with GPT Live is kept, "" for nowhere. Calls are some to begin with.
	CallsFile string
	Reveal    func(path string) error // shows a file in the Finder; nil: there is none
	Calls     []Call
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
	At(path string) ([]ConfigFile, error) // what a path the user typed has: a file, or a folder with some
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
	case "codex":
		return "ChatGPT"
	case "cursor":
		return "Cursor"
	case "opencode":
		return "OpenCode"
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
	kvo := filepath.Join(home, ".kevaso", "config.yaml")
	paths := append(append([]string{kvo}, dropIns(kvo)...), filepath.Join(home, ".kube", "config"))
	// $KVO_CONFIG and $KUBECONFIG name the files kvo and kubectl use instead (KUBECONFIG may list
	// several).
	if p := os.Getenv("KVO_CONFIG"); p != "" {
		paths = append(append([]string{p}, dropIns(p)...), paths...)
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

// dropIns are the files other programs, like credential-vault, put their contexts in, which kvo adds to those of its
// config: config.d next to it.
func dropIns(config string) []string {
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(config), "config.d", "*.yaml"))
	return files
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

const (
	mostConfig  = 1 << 20 // bytes; what is larger is something else
	mostEntries = 500     // looked at in a folder
)

// At takes a path as one types it in a shell: with ~ or $HOME, in quotes. In a folder it looks for configs, and in the
// folders right in it: the keys and certificates next to them aren't read.
func (d FileDiscoverer) At(path string) ([]ConfigFile, error) {
	path = strings.Trim(strings.TrimSpace(path), `"'`)
	if path == "" {
		return nil, errors.New("type a path first")
	}
	at := os.ExpandEnv(path)
	if home, err := os.UserHomeDir(); err == nil {
		if at == "~" {
			at = home
		} else if at = target.Path(at); !filepath.IsAbs(at) {
			at = filepath.Join(home, at)
		}
	}
	at = filepath.Clean(at)
	info, err := os.Stat(at)
	if errors.Is(err, os.ErrNotExist) {
		if filepath.Base(at) == "config.yaml" { // kvo works without one too
			var out []ConfigFile
			for _, p := range dropIns(at) {
				if f, err := d.Read(p); err == nil && len(f.Contexts) > 0 {
					out = append(out, f)
				}
			}
			if len(out) > 0 {
				return out, nil
			}
		}
		return nil, fmt.Errorf("there is nothing at %s", tildePath(at))
	} else if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		f, err := d.Read(at)
		if err != nil {
			return nil, err
		}
		return []ConfigFile{f}, nil
	}
	var out []ConfigFile
	seen := 0
	err = filepath.WalkDir(at, func(p string, e fs.DirEntry, err error) error {
		if p == at {
			return err
		}
		if seen++; seen > mostEntries {
			return fs.SkipAll
		}
		if err != nil { // a folder in it that can't be read
			return nil
		}
		if e.IsDir() {
			if filepath.Dir(p) != at || strings.HasPrefix(e.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if x := strings.ToLower(filepath.Ext(p)); !slices.Contains([]string{"", ".yaml", ".yml", ".conf", ".config", ".kubeconfig"}, x) {
			return nil
		}
		if i, err := os.Stat(p); err != nil || !i.Mode().IsRegular() || i.Size() > mostConfig {
			return nil
		}
		if f, err := d.Read(p); err == nil && len(f.Contexts) > 0 {
			out = append(out, f)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no kvo config or kubeconfig in %s", tildePath(at))
	}
	return out, nil
}

func tildePath(p string) string {
	home, _ := os.UserHomeDir()
	if home != "" && strings.HasPrefix(p, home+string(os.PathSeparator)) {
		return "~" + p[len(home):]
	}
	return p
}
