package fake

import (
	"fmt"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
)

// Wiring is everything fake. seed starts the fake clusters with a few agents and sessions.
func Wiring(seed bool) backend.Wiring {
	w := NewWorld(seed)
	mode := "fake"
	if seed {
		mode = "demo"
	}
	return backend.Wiring{
		Mode:     mode,
		Open:     w.Open,
		Discover: discover{},
		Model:    &Model{},
		Memory:   &Memory{},
		Voice:    &Voice{},
		Programs: Programs,
		Models:   Models,
	}
}

// Programs are the two the POC requires (claude, cursor) until program/ registers real ones.
func Programs() []backend.ProgramChoice {
	return []backend.ProgramChoice{
		{Kind: "claude", Label: backend.ProgramLabel("claude"), Available: true},
		{Kind: "cursor", Label: backend.ProgramLabel("cursor"), Available: true},
	}
}

// Models are the choices the design shows for Shalom's model.
var Models = []backend.ModelChoice{
	{ID: "claude-sonnet-5-5", Label: "Claude Sonnet 5.5 · Anthropic"},
	{ID: "gpt", Label: "GPT · OpenAI"},
	{ID: "gpt-live-1.1", Label: "GPT-Live 1.1 · OpenAI, voice"},
	{ID: "qwen3.5:4b", Label: "qwen3.5:4b · Ollama, on this Mac"},
	{ID: "mcp", Label: "Any model through MCP"},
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
