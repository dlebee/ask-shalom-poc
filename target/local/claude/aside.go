package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/dlebee/ask-shalom-poc/shalom/cli"
)

// A side question goes to a copy of the conversation, which can use no tools and isn't kept: the session itself never
// hears of it, also while it is at work. The copy reads the whole conversation once.

const asideWords = `[This is a side question from the user, who hears your answer spoken. Don't go on with the work; nothing you say here is kept. Answer from what you know in at most three short, plain sentences, without lists, code or file paths.]
`

func asideArgs(id, model string) []string {
	args := []string{"-p", "--resume", id, "--fork-session", "--no-session-persistence", "--tools", "", "--strict-mcp-config",
		"--name", "ask-shalom-cli-aside", "--output-format", "json"} // that name keeps it out of the list
	if model != "" {
		args = append(args, "--model", model)
	}
	return args
}

// Aside implements target.Aside.
func (c *client) Aside(ctx context.Context, name, question string) (string, error) {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(r.cwd); err != nil || !st.IsDir() {
		return "", fmt.Errorf("the folder %s works in is gone", r.Name)
	}
	bin, err := cli.Find("claude")
	if err != nil {
		return "", errors.New("Claude Code isn't installed on this computer")
	}
	cmd := exec.CommandContext(ctx, bin, asideArgs(r.id, r.model)...)
	cmd.Dir, cmd.Env = r.cwd, ownEnv()
	cmd.Stdin = strings.NewReader(asideWords + question)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", errors.New("it took too long")
	}
	says, wrong := asideAnswer(out)
	if says == "" && wrong == "" && err != nil {
		wrong = err.Error()
	}
	if wrong != "" {
		return "", errors.New(wrong)
	}
	return says, nil
}

// asideAnswer reads the result: one event, or a list of them that ends with it.
func asideAnswer(out []byte) (says, wrong string) {
	type event struct {
		Type   string `json:"type"`
		Error  bool   `json:"is_error"`
		Result string `json:"result"`
	}
	var all []event
	if out = bytes.TrimSpace(out); json.Unmarshal(out, &all) != nil {
		var one event
		if json.Unmarshal(out, &one) != nil {
			return "", "Claude Code gave no answer"
		}
		all = []event{one}
	}
	for _, e := range all {
		if e.Type == "result" {
			if says = strings.TrimSpace(e.Result); e.Error || says == "" {
				says, _, _ = strings.Cut(says, "\n")
				return "", strings.TrimSpace("Claude Code stopped with an error. " + says)
			}
			return says, ""
		}
	}
	return "", "Claude Code gave no answer"
}
