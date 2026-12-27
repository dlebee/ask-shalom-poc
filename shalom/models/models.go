// Package models picks Shalom's model from a spec string, for every client (CLI, MCP, desktop):
// ollama[:TAG] (local, default), claude[:MODEL] or cursor[:MODEL] (the signed-in CLIs). No API keys.
package models

import (
	"fmt"
	"os"
	"strings"

	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/cli"
	"github.com/dlebee/ask-shalom-poc/shalom/ollama"
)

// New returns the model for spec and a function that releases it.
func New(spec string) (shalom.Model, func(), error) {
	kind, arg, _ := strings.Cut(spec, ":")
	switch kind {
	case "", "ollama", "qwen":
		return ollama.New(arg), func() {}, nil
	case "claude", "cursor":
		m, err := cli.New(cli.Kind(kind), arg)
		if err != nil {
			return nil, nil, err
		}
		return m, func() { m.Close() }, nil
	}
	return nil, nil, fmt.Errorf("unknown model %q: ollama[:tag], claude[:model], cursor[:model]", spec)
}

// Default is $ASK_SHALOM_MODEL, else local Qwen through Ollama.
func Default() string {
	if m := os.Getenv("ASK_SHALOM_MODEL"); m != "" {
		return m
	}
	return "ollama:" + ollama.DefaultModel
}
