// Package models picks Shalom's model from a spec string, for every client (CLI, MCP, desktop):
// ollama[:TAG] (local, default), claude[:MODEL] or cursor[:MODEL] (the signed-in CLIs). No API keys.
package models

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/cli"
	"github.com/dlebee/ask-shalom-poc/shalom/ollama"
)

// New returns the model for spec and a function that releases it.
func New(spec string) (shalom.Model, func(), error) { return Pick(session.ModelPick{Model: spec}) }

// Ollama has the local models come from the Ollama at addr; empty: this Mac's. With check it has to answer.
func Ollama(ctx context.Context, addr string, check bool) error {
	before := ollama.Server()
	if err := ollama.Use(addr); err != nil {
		return err
	}
	if !check || addr == "" {
		return nil
	}
	if _, err := ollama.Installed(ctx); err != nil {
		at := ollama.Server()
		_ = ollama.Use(before)
		return fmt.Errorf("no Ollama answers at %s. On that machine it has to listen on the network: OLLAMA_HOST=0.0.0.0 (%w)", at, err)
	}
	return nil
}

// Pick is New with a context size, such as 64k, for a local model.
func Pick(p session.ModelPick) (shalom.Model, func(), error) {
	spec := p.Model
	kind, arg, _ := strings.Cut(spec, ":")
	switch kind {
	case "", "ollama", "qwen":
		m := ollama.New(arg)
		if p.Window != "" {
			n, err := tokens(p.Window)
			if err != nil {
				return nil, nil, err
			}
			m.Context = n
		}
		return m, func() {}, nil
	case "claude", "cursor":
		if kind == "cursor" && p.Effort != "" {
			arg = cli.WithEffort(arg, p.Effort)
		}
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

// sizes offered for a local model, up to what it can take. The first is its own.
var sizes = []string{"32k", "8k", "16k", "64k", "128k", "256k"}

// tokens: 32k is 32,768, as these models count.
func tokens(size string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSuffix(size, "k"))
	if err != nil || !strings.HasSuffix(size, "k") || n < 4 || n > 1024 {
		return 0, fmt.Errorf("bad context size %q", size)
	}
	return n * 1024, nil
}

// List is what this Mac can use as Shalom's model right now.
func List(ctx context.Context) []session.Model {
	out := []session.Model{}
	local, _ := ollama.Installed(ctx) // Ollama not running: none
	where := "Ollama · on this Mac"
	if h := ollama.Where(); h != "" {
		where = "Ollama · on " + h
	}
	for _, name := range slices.Sorted(maps.Keys(local)) {
		m := session.Model{ID: "ollama:" + name, Name: name, Group: where}
		for _, s := range sizes {
			if n, _ := tokens(s); n <= local[name] {
				m.Windows = append(m.Windows, session.Window{Size: s})
			}
		}
		out = append(out, m)
	}
	if _, err := cli.Find("claude"); err == nil {
		for _, m := range cli.ClaudeModels(ctx) {
			if !m.Default {
				out = append(out, session.Model{ID: "claude:" + m.ID, Name: "Claude " + m.Name, Group: "Claude Code · your Claude account", Older: m.Older})
			}
		}
	}
	if _, err := cli.Find("cursor-agent"); err == nil {
		const cursors = "Cursor · your Cursor account"
		out = append(out, session.Model{ID: "cursor", Name: "Cursor's own choice", Group: cursors})
		for _, m := range cli.CursorModels(ctx) { // signed out: none
			m.ID, m.Group = "cursor:"+m.ID, cursors
			out = append(out, m)
		}
	}
	for i := range out {
		out[i].Default = out[i].ID == Default()
	}
	return out
}

// kept is the last model that was picked for the background: a signed-in CLI takes a while to start.
var kept struct {
	sync.Mutex
	pick    session.ModelPick
	m       shalom.Model
	release func()
}

// Background is the model for what nobody waits for (shalom/background). Without a pick that is the small one on this
// machine, or the one Shalom uses if it is here too, so that no second one is loaded: what sessions say stays here then,
// wherever the other local models run.
func Background(p, shaloms session.ModelPick) (shalom.Model, error) {
	if p.Model != "" {
		kept.Lock()
		defer kept.Unlock()
		if kept.m != nil && kept.pick == p {
			return kept.m, nil
		}
		m, release, err := Pick(p)
		if err != nil {
			return nil, err
		}
		if o, ok := m.(*ollama.Model); ok && p.Window == "" {
			o.Context, o.KeepAlive = 8192, "5m"
		}
		if kept.release != nil {
			time.AfterFunc(2*time.Minute, kept.release) // it may be at work
		}
		kept.pick, kept.m, kept.release = p, m, release
		return m, nil
	}
	if strings.HasPrefix(shaloms.Model, "ollama") && ollama.Where() == "" {
		if own, _, err := Pick(shaloms); err == nil {
			return own, nil
		}
	}
	m := ollama.New("")
	m.Context, m.KeepAlive = 8192, "5m"
	if m.URL = "http://127.0.0.1:11434"; ollama.Where() == "" {
		m.URL = ollama.Server()
	}
	return m, nil
}
