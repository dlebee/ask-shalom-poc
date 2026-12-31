package fake

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/app/internal/usage"
	"github.com/dlebee/ask-shalom-poc/app/internal/vault"
	"github.com/dlebee/ask-shalom-poc/pictures"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/target/local/openmodels"
)

// Wiring is everything fake. seed starts the fake clusters with a few agents and sessions.
func Wiring(seed bool) backend.Wiring {
	w := NewWorld(seed)
	mode := "fake"
	if seed {
		mode = "demo"
	}
	own := filepath.Join(os.TempDir(), fmt.Sprintf("ask-shalom-demo-%d", os.Getpid())) // never the real one
	pictures.Dir = func() string { return filepath.Join(own, "pictures") }
	return backend.Wiring{
		Mode:      mode,
		Open:      w.Open,
		Discover:  discover{},
		Model:     &Model{},
		Memory:    &Memory{},
		Voice:     &Voice{},
		Vault:     &keeper{},
		ClaudeDir: own,
		Ollama:    func(context.Context, string, bool) error { return nil },
		Programs:  Programs,
		Servers:   &openmodels.Servers{File: filepath.Join(own, "servers.json"), Keys: keys{}},
		Calls:     madeCalls(),
		Usage: func(context.Context) []usage.Account {
			at := time.Now().Add(31 * time.Hour).UnixMilli()
			return []usage.Account{{Name: "Claude", Plan: "Max", Limits: []usage.Limit{{Name: "5 hours", Percent: 22, Resets: time.Now().Add(2 * time.Hour).UnixMilli()}, {Name: "Week", Percent: 73, Resets: at}, {Name: "Week, Fable", Percent: 78, Resets: at}}}, {Name: "ChatGPT", Plan: "Pro", Limits: []usage.Limit{{Name: "Week", Percent: 1, Resets: at}}}, {Name: usage.Grok, SignIn: true, Limits: []usage.Limit{}}}
		},
		Background: func(p, _ session.ModelPick) (shalom.Model, error) { return &small{Model: Model{name: p.Model}}, nil },
		Choices:    func(context.Context) []session.Model { return models },
		NewModel: func(p session.ModelPick) (shalom.Model, func(), error) {
			n, _ := strconv.Atoi(strings.TrimSuffix(p.Window, "k"))
			return &Model{name: p.Model, size: n}, func() {}, nil
		},
	}
}

// keys is a keychain that forgets.
type keys map[string]string

func (k keys) Get(_ context.Context, at string) (string, error) { return k[at], nil }
func (k keys) Set(_ context.Context, at, key string) error      { k[at] = key; return nil }

// keeper is a credential-vault with one closed vault.
type keeper struct{ open atomic.Bool }

func (k *keeper) State(context.Context) vault.State {
	return vault.State{Installed: true, Running: true, Paired: true, Version: "demo", Vaults: []vault.Vault{{Name: "dev", Open: k.open.Load()}}}
}
func (k *keeper) Open(context.Context, string, string) error { k.open.Store(true); return nil }

// Programs are the two the POC requires (claude, grok) until program/ registers real ones.
func Programs() []backend.ProgramChoice {
	return []backend.ProgramChoice{
		{Kind: "claude", Label: backend.ProgramLabel("claude"), Available: true},
		{Kind: "grok", Label: backend.ProgramLabel("grok"), Available: true},
	}
}

// models are the kinds of choice there are for Shalom's model.
var models = []session.Model{
	{ID: "ollama:qwen3.5:4b", Name: "qwen3.5:4b", Group: "Ollama · on this Mac", Default: true, Windows: []session.Window{{Size: "32k"}, {Size: "8k"}, {Size: "16k"}, {Size: "64k"}, {Size: "128k"}, {Size: "256k"}}},
	{ID: "claude:opus", Name: "Claude Opus 5.6", Group: "Claude Code · your Claude account"},
	{ID: "claude:sonnet", Name: "Claude Sonnet 5.6", Group: "Claude Code · your Claude account"},
	{ID: "claude:haiku", Name: "Claude Haiku 5.5", Group: "Claude Code · your Claude account"},
	{ID: "claude:claude-opus-5-5", Name: "Claude Opus 5.5", Group: "Claude Code · your Claude account", Older: true},
	{ID: "claude:claude-haiku-4-5", Name: "Claude Haiku 4.5", Group: "Claude Code · your Claude account", Older: true},
	{ID: "cursor", Name: "Cursor's own choice", Group: "Cursor · your Cursor account"},
	{ID: "cursor:composer", Name: "Composer", Group: "Cursor · your Cursor account"},
	{ID: "cursor:grok", Name: "Grok", Group: "Cursor · your Cursor account"},
	{ID: "cursor:opus", Name: "Claude Opus", Group: "Cursor · your Cursor account"},
}

type discover struct{}

var files = []backend.ConfigFile{
	{Path: "~/.kevaso/config.yaml", Platform: "kevaso", Contexts: []string{"personal", "gluwa", "staging", "demo"}},
	{Path: "~/.kevaso/config.d/credential-vault-dev-kevaso.yaml", Platform: "kevaso", Contexts: []string{"dev/office"}},
	{Path: "~/.kube/config", Platform: "kubernetes", Contexts: []string{"lab", "kind-dev"}},
}

func (discover) Known() []backend.ConfigFile { return files }

func (d discover) At(path string) ([]backend.ConfigFile, error) {
	if path == "~/.kevaso/clusters" {
		return []backend.ConfigFile{{Path: path + "/home", Platform: "kevaso", Contexts: []string{"home"}}, {Path: path + "/work", Platform: "kevaso", Contexts: []string{"work"}}}, nil
	}
	f, err := d.Read(path)
	if err != nil {
		return nil, err
	}
	return []backend.ConfigFile{f}, nil
}

func (discover) Read(path string) (backend.ConfigFile, error) {
	for _, f := range files {
		if f.Path == path {
			return f, nil
		}
	}
	return backend.ConfigFile{}, fmt.Errorf("fake data reads only the sample config files, not %s", path)
}
