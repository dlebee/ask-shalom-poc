package acpagent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom/cli"
	"github.com/dlebee/ask-shalom-poc/target/local/openmodels"
)

const KindOpenCode = "opencode"

// OpenCode is the one for open models: of a server the owner added (openmodels), of the Ollama on this Mac, or whatever they
// set up in OpenCode itself.
func OpenCode() *Program {
	p := newProgram(KindOpenCode, "OpenCode")
	p.command = func() ([]string, error) {
		bin, err := cli.Find("opencode")
		if err != nil {
			return nil, errors.New("OpenCode isn't on this Mac: brew install opencode, then try again")
		}
		return []string{bin, "acp"}, nil
	}
	p.servers = openmodels.Here()
	p.env = func(ctx context.Context) ([]string, error) { return openCodeEnv(ctx, p.servers) }
	p.version = p.servers.Version
	return p
}

type obj = map[string]any

// openCodeEnv has OpenCode know the servers and ask before it changes or runs something, without a word in its own files.
// The keys are in variables of its process, not in the configuration.
func openCodeEnv(ctx context.Context, servers *openmodels.Servers) ([]string, error) {
	ask := func(action, resource, effect string) obj {
		return obj{"action": action, "resource": resource, "effect": effect}
	}
	// The last one that fits counts. Reading and searching in the folder doesn't ask.
	conf := obj{"permissions": []obj{
		ask("shell", "*", "ask"), ask("edit", "*", "ask"), ask("external_directory", "*", "ask"), ask("webfetch", "*", "ask"),
		// Claude's skills are of no use to it and would double what a slow server has to read first. Its questions with choices
		// can't be answered here: it asks in words then.
		ask("skill", "*", "deny"), ask("question", "*", "deny"),
		ask("shell", "ls *", "allow"), ask("shell", "pwd", "allow"), ask("shell", "git status *", "allow"),
	}}
	env := append(os.Environ(), "OPENCODE_DISABLE_FREE_MODELS=1", // those of its makers: what is said would go to them
		"OPENCODE_DISABLE_AUTOUPDATE=1")
	providers := obj{}
	all, err := servers.List()
	if err != nil {
		return nil, err
	}
	for i, s := range all {
		key, err := servers.Key(ctx, s.URL)
		if err != nil {
			return nil, fmt.Errorf("the key of %s: %w", s.Name, err)
		}
		look, cancel := context.WithTimeout(ctx, 5*time.Second)
		if now, err := openmodels.Ask(look, s.URL, key); err == nil && len(now) > 0 {
			s.Models = now // else the ones it had: the server may be back by the time it is used
		}
		cancel()
		models := obj{}
		for _, m := range s.Models {
			models[m] = obj{"name": m}
		}
		if len(models) == 0 {
			continue
		}
		name := fmt.Sprintf("ASK_SHALOM_MODEL_KEY_%d", i+1)
		env = append(env, name+"="+cmp.Or(key, "none"))
		providers[s.ID()] = obj{"name": s.Name, "env": []string{name}, "package": "@opencode/ai/providers/openai-compatible",
			"settings": obj{"baseURL": s.URL}, "models": models}
		if _, ok := conf["model"]; !ok {
			conf["model"] = s.ID() + "/" + s.Models[0]
		}
	}
	if len(providers) > 0 {
		conf["providers"] = providers
	}
	b, err := json.Marshal(conf)
	if err != nil {
		return nil, err
	}
	env = slices.DeleteFunc(env, func(v string) bool { return strings.HasPrefix(v, "OPENCODE_CONFIG_CONTENT=") })
	return append(env, "OPENCODE_CONFIG_CONTENT="+string(b)), nil
}
