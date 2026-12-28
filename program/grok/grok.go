// Package grok is the Grok Build program: the unified `grok` CLI (2.0+), which replaced the Cursor
// CLI (`cursor-agent`). Screens were read from grok 2.0.25 (screens_test.go has them).
package grok

import (
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/program"
)

const Kind = "grok"

// Image is the agent image built from images/agent-grok.
var Image = "ask-shalom/agent-grok:poc"

type Program struct{}

func init() { program.Register(Program{}) }

func (Program) Kind() string { return Kind }

func (Program) Validate(spec v1.ProgramSpec) error {
	if !strings.EqualFold(spec.Kind, Kind) {
		return fmt.Errorf("grok: program kind is %q", spec.Kind)
	}
	if spec.Claude != nil {
		return fmt.Errorf("grok: spec.program.claude is set; use spec.program.grok")
	}
	if o := spec.Grok; o != nil && strings.ContainsAny(o.Model, " \t\n") {
		return fmt.Errorf("grok: model %q has spaces", o.Model)
	}
	return nil
}

func (Program) Image(v1.ProgramSpec) string { return Image }

// installCLI puts the latest stable grok in /opt/grok (images/agent-grok runs the same file).
//
//go:embed install.sh
var installCLI string

func (Program) Install() []string {
	return []string{
		"apt-get update && apt-get install -y --no-install-recommends tmux ca-certificates curl git ripgrep procps",
		program.ToolchainsScript,
		installCLI,
	}
}

// SessionCommand: --trust skips the folder trust screen (the agent's workspace is its own).
func (Program) SessionCommand(spec v1.ProgramSpec, name, id, prompt string) []string {
	return argv(spec, name, prompt, "--session-id", id)
}

func (Program) ResumeCommand(spec v1.ProgramSpec, name, id, prompt string) []string {
	return argv(spec, name, prompt, "--resume", id)
}

func argv(spec v1.ProgramSpec, name, prompt string, conversation ...string) []string {
	cmd := append([]string{"grok", "--trust"}, conversation...)
	cmd = append(cmd, "--allow", program.PaneRule, "--rules", program.Briefing(name))
	if o := spec.Grok; o != nil {
		if o.Model != "" {
			cmd = append(cmd, "--model", o.Model)
		}
		if o.Effort != "" {
			cmd = append(cmd, "--reasoning-effort", o.Effort)
		}
		if o.AutoApprove {
			cmd = append(cmd, "--always-approve")
		}
	}
	if prompt != "" {
		cmd = append(cmd, "--", prompt)
	}
	return cmd
}

// RemoteControl opens the /remote panel in the session. Turning it on there and pairing a phone are
// the owner's steps: Grok asks for both on screen, once per agent.
func (Program) RemoteControl(v1.ProgramSpec, string, []string) ([]string, string, error) {
	return nil, "/remote", nil
}

// Login: Grok reads its credentials file again whenever it changes, and refreshes it itself.
func (Program) Login() program.LoginDelivery {
	return program.LoginDelivery{Key: "auth.json", File: ".grok/auth.json"}
}

// LoginCheck reads only: Grok's own credentials file, or an API key in the environment.
func (Program) LoginCheck() []string {
	return []string{"sh", "-c", `[ -n "$XAI_API_KEY" ] || grep -qs '[a-z]' "${GROK_HOME:-$HOME/.grok}/auth.json"`}
}

const (
	LoginAsk    = "sign in:"
	signInMenu  = "Choose a sign-in method"
	signInWait  = "Waiting for approval"
	runningHint = "Ctrl+c:cancel"
)

// row is one option of a permission prompt: "3 (●) Yes, proceed". The always-approve row has no
// number, so it can't match.
var row = regexp.MustCompile(`^(\d) \([○●]\) (.+)$`)

// once are the rows that allow this one call and nothing more. "Always allow: …" can be row 1 and
// "Yes, allow edits in …" row 2, so an answer picks its row by text, never by place.
var once = regexp.MustCompile(`^Yes(, (proceed|allow once|send once|run this subagent))?$`)

func (Program) Answer(screen []string, approve bool) (string, error) {
	lines := tail(screen, 60)
	if has(lines, signInMenu) || (has(lines, signInWait) && has(lines, "Use this link")) {
		return "", errors.New("sign in from the app; it reaches the agent by itself")
	}
	for _, o := range options(lines) {
		if approve && once.MatchString(o.text) || !approve && strings.HasPrefix(o.text, "No") {
			return o.key, nil
		}
	}
	return "", errors.New("this question has no plain yes or no; answer it in the session")
}

func (Program) State(screen []string) (v1.SessionState, string) {
	lines := tail(screen, 60)
	switch {
	case has(lines, signInMenu):
		return v1.SessionNeedsYou, LoginAsk + " this agent is not signed in to Grok Build; sign in from the app"
	case has(lines, signInWait) && has(lines, "Use this link"):
		return v1.SessionNeedsYou, LoginAsk + " this agent is not signed in to Grok Build; sign in from the app"
	}
	// The bottom line is the key help; it is all that tells a running turn from a finished one.
	bottom := ""
	for i := len(lines) - 1; i >= 0 && bottom == ""; i-- {
		if strings.Contains(lines[i], "Ctrl+") || strings.Contains(lines[i], ":select") {
			bottom = lines[i]
		}
	}
	if len(options(lines)) > 0 && strings.Contains(bottom, ":select") {
		return v1.SessionNeedsYou, question(lines)
	}
	if strings.Contains(bottom, runningHint) {
		return v1.SessionRunning, ""
	}
	// Whether a turn has ended is told by the session service (it saw the session working).
	return v1.SessionIdle, ""
}

// tokens is "19k / 256k", at the top right of the screen.
var tokens = regexp.MustCompile(`(?:^|\s)(\d+(?:\.\d+)?)([kKmM]?) / (\d+(?:\.\d+)?)([kKmM]?)(?:\s|$)`)

func (Program) ContextUse(screen []string, _ string) (used, max int) {
	for _, l := range screen[:min(len(screen), 4)] {
		if m := tokens.FindStringSubmatch(l); m != nil {
			return count(m[1], m[2]), count(m[3], m[4])
		}
	}
	return 0, 0
}

func count(n, unit string) int {
	f, _ := strconv.ParseFloat(n, 64)
	switch strings.ToLower(unit) {
	case "k":
		f *= 1e3
	case "m":
		f *= 1e6
	}
	return int(f)
}

type option struct{ key, text string }

func options(lines []string) []option {
	var out []option
	for _, l := range lines {
		if m := row.FindStringSubmatch(clean(l)); m != nil {
			out = append(out, option{m[1], m[2]})
		}
	}
	return out
}

// question is the prompt's title and the command it is about.
func question(lines []string) string {
	var parts []string
	for _, l := range lines {
		c := clean(l)
		if t, ok := strings.CutPrefix(c, "›"); ok {
			parts = []string{strings.TrimSpace(t)}
			continue
		}
		if len(parts) == 0 || c == "" {
			continue
		}
		if row.MatchString(c) || strings.Contains(c, "widen/narrow scope") {
			break
		}
		parts = append(parts, c)
	}
	if len(parts) == 0 {
		return "it is waiting for an answer"
	}
	return strings.Join(parts, " · ")
}

func has(lines []string, s string) bool {
	for _, l := range lines {
		if strings.Contains(l, s) {
			return true
		}
	}
	return false
}

func clean(l string) string {
	return strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "│┃╭╮╰╯─ "))
}

func tail(screen []string, n int) []string {
	end := len(screen)
	for end > 0 && strings.TrimSpace(screen[end-1]) == "" {
		end--
	}
	return withoutSidebar(screen[max(0, end-n):end])
}

// withoutSidebar cuts off the list of sessions Grok can show on the left when signed in: everything
// up to a "│" that nearly every line has in the same column.
func withoutSidebar(lines []string) []string {
	count := map[int]int{}
	split := make([][]rune, len(lines))
	for i, l := range lines {
		split[i] = []rune(l)
		for c := 15; c < min(70, len(split[i])); c++ {
			if split[i][c] == '│' {
				count[c]++
			}
		}
	}
	for c, n := range count {
		if len(lines) < 10 || n*10 < len(lines)*9 {
			continue
		}
		out := make([]string, len(lines))
		for i, r := range split {
			if len(r) > c {
				out[i] = string(r[c+1:])
			}
		}
		return out
	}
	return lines
}
