// Package cursor is the Cursor CLI program (`cursor-agent`, also installed as `agent`), which runs
// Grok Build and other models. Screen markers were read from cursor-agent 2026.12.23-045d656.
package cursor

import (
	"errors"
	"fmt"
	"strings"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/program"
)

const Kind = "cursor"

// Image is the agent image built from images/agent-cursor.
var Image = "ask-shalom/agent-cursor:poc"

type Program struct{}

func init() { program.Register(Program{}) }

func (Program) Kind() string { return Kind }

func (Program) Validate(spec v1.ProgramSpec) error {
	if !strings.EqualFold(spec.Kind, Kind) {
		return fmt.Errorf("cursor: program kind is %q", spec.Kind)
	}
	if spec.Claude != nil {
		return fmt.Errorf("cursor: spec.program.claude is set; use spec.program.cursor")
	}
	if o := spec.Cursor; o != nil && strings.ContainsAny(o.Model, " \t\n") {
		return fmt.Errorf("cursor: model %q has spaces", o.Model)
	}
	return nil
}

func (Program) Image(v1.ProgramSpec) string { return Image }

func (Program) Install() []string {
	return []string{
		"apt-get update && apt-get install -y --no-install-recommends tmux ca-certificates curl git ripgrep procps",
		program.ToolchainsScript,
		"curl -fsSL https://cursor.com/install | bash",
		`cp -a "$(dirname "$(readlink -f "$HOME/.local/bin/cursor-agent")")" /opt/cursor-agent && ln -sf /opt/cursor-agent/cursor-agent /usr/local/bin/cursor-agent`,
	}
}

// SessionCommand: --trust skips the workspace trust screen (the agent's workspace is its own).
func (Program) SessionCommand(spec v1.ProgramSpec, name, prompt string) []string {
	cmd := []string{"cursor-agent", "--trust"}
	if o := spec.Cursor; o != nil {
		if o.Model != "" {
			cmd = append(cmd, "--model", o.Model)
		}
		if o.AutoApprove {
			cmd = append(cmd, "--force")
		}
	}
	if prompt != "" {
		cmd = append(cmd, "--", prompt)
	}
	return cmd
}

// ErrNoRemote: cursor-agent 2026.12.23 has no /remote. Remote Control (/remote) is in xAI's Grok
// Build CLI (`grok` 2.0+), a different program; see NOTES-programs.md.
var ErrNoRemote = errors.New("cursor-agent has no Remote Control (/remote is in the grok CLI, Grok Build 2.0+)")

func (Program) RemoteControl(v1.ProgramSpec, string, []string) ([]string, string, error) {
	return nil, "", ErrNoRemote
}

// Answer: approval menus are "Run (once) (y)" / "Skip (esc or n)".
func (Program) Answer(approve bool) string {
	if approve {
		return "y"
	}
	return "n"
}

// LoginCheck reads only: ~/.config/cursor/auth.json (Linux) or an API key in the environment.
// `cursor-agent status` exits 0 even when logged out, so it can't be the check.
func (Program) LoginCheck() []string {
	return []string{"sh", "-c", `[ -n "$CURSOR_API_KEY" ] || [ -n "$GROK_BUILD_API_KEY" ] || grep -qs '"refreshToken"' "${XDG_CONFIG_HOME:-$HOME/.config}/cursor/auth.json" || grep -qs '"accessToken"' "${XDG_CONFIG_HOME:-$HOME/.config}/cursor/auth.json"`}
}

const LoginAsk = "sign in:"

func (Program) State(screen []string) (v1.SessionState, string) {
	lines := tail(screen, 60)
	has := func(s string) bool {
		for _, l := range lines {
			if strings.Contains(l, s) {
				return true
			}
		}
		return false
	}
	switch {
	case has("Press any key to log in") || has("Not logged in"):
		return v1.SessionNeedsYou, LoginAsk + " the Cursor CLI is not signed in; the owner signs in inside the agent"
	case has("Signing in") && has("cursor.com/login"):
		// After a key on the screen above: the sign-in link (seen 2026-12-27, 2026.12.23-045d656).
		return v1.SessionNeedsYou, LoginAsk + " the Cursor CLI is waiting for its sign-in link to be opened; the owner signs in inside the agent"
	case has("Do you trust the contents of this directory"):
		return v1.SessionNeedsYou, "trust this workspace?"
	}
	if i := last(lines, func(l string) bool { return strings.Contains(l, "(esc or n)") }); i >= 0 {
		return v1.SessionNeedsYou, ask(lines, i)
	}
	if has("Waiting for approval") {
		return v1.SessionNeedsYou, "approve the pending tool call?"
	}
	if has("ctrl+c to stop") || has("Generating") {
		return v1.SessionRunning, ""
	}
	if i := last(lines, func(l string) bool { return strings.Contains(l, "Error:") || strings.Contains(l, "error:") }); i >= 0 && i >= len(lines)-6 {
		return v1.SessionFailed, clean(lines[i])
	}
	// Whether a turn has ended is told by the session service (it saw the session working).
	return v1.SessionIdle, ""
}

// ask is the text above the approval menu: the command or file it is about.
func ask(lines []string, opt int) string {
	start := opt // the first menu line: the topmost "(y)" option within 8 lines
	for k := opt; k >= max(0, opt-8); k-- {
		if strings.Contains(lines[k], "(y)") {
			start = k
		}
	}
	var parts []string
	for i := max(0, start-6); i < start; i++ {
		if c := clean(lines[i]); c != "" {
			parts = append(parts, c)
		}
	}
	if len(parts) == 0 {
		return "approve the pending tool call?"
	}
	return strings.Join(parts, " · ")
}

func clean(l string) string {
	return strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "│┃╭╮╰╯─"))
}

func tail(screen []string, n int) []string {
	end := len(screen)
	for end > 0 && strings.TrimSpace(screen[end-1]) == "" {
		end--
	}
	return screen[max(0, end-n):end]
}

func last(lines []string, f func(string) bool) int {
	for i := len(lines) - 1; i >= 0; i-- {
		if f(lines[i]) {
			return i
		}
	}
	return -1
}
