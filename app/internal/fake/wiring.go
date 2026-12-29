package fake

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/app/internal/vault"
	"github.com/dlebee/ask-shalom-poc/pictures"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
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
		Suggest: func(context.Context, session.ModelPick, []session.Message) (session.Suggestion, error) {
			return session.Suggestion{Status: "Docs drafted, not pushed yet", Replies: []string{"Push it", "Show me the report", "Not yet"}}, nil
		},
		Choices: func(context.Context) []session.Model { return models },
		NewModel: func(p session.ModelPick) (shalom.Model, func(), error) {
			n, _ := strconv.Atoi(strings.TrimSuffix(p.Window, "k"))
			return &Model{name: p.Model, size: n}, func() {}, nil
		},
	}
}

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
	{ID: "ollama:qwen3.5:4b", Name: "qwen3.5:4b, on this Mac", Default: true, Windows: []session.Window{{Size: "32k"}, {Size: "8k"}, {Size: "16k"}, {Size: "64k"}, {Size: "128k"}, {Size: "256k"}}},
	{ID: "claude:haiku", Name: "Claude Haiku, your Claude account"},
	{ID: "claude:sonnet", Name: "Claude Sonnet, your Claude account"},
}

type discover struct{}

var files = []backend.ConfigFile{
	{Path: "~/.kevaso/config.yaml", Platform: "kevaso", Contexts: []string{"personal", "gluwa", "staging", "demo"}},
	{Path: "~/.kube/config", Platform: "kubernetes", Contexts: []string{"lab", "kind-dev"}},
}

func (discover) Known() []backend.ConfigFile { return files }

func (discover) Read(path string) (backend.ConfigFile, error) {
	for _, f := range files {
		if f.Path == path {
			return f, nil
		}
	}
	return backend.ConfigFile{}, fmt.Errorf("fake data reads only the sample config files, not %s", path)
}
