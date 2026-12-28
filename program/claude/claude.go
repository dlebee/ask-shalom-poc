// Package claude is the Claude Code program: the `claude` CLI run interactively in tmux.
// Screen markers were read from Claude Code 2.1.358 (see NOTES-programs.md for what was verified).
package claude

import (
	"fmt"
	"strings"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/program"
)

const Kind = "claude"

// Image is the agent image built from images/agent-claude.
var Image = "ask-shalom/agent-claude:poc"

// PermissionModes are the values `claude --permission-mode` accepts (2.1.358), plus "default".
var PermissionModes = []string{"default", "acceptEdits", "auto", "bypassPermissions", "manual", "dontAsk", "plan"}

type Program struct{}

func init() { program.Register(Program{}) }

func (Program) Kind() string { return Kind }

func (Program) Validate(spec v1.ProgramSpec) error {
	if !strings.EqualFold(spec.Kind, Kind) {
		return fmt.Errorf("claude: program kind is %q", spec.Kind)
	}
	if spec.Grok != nil {
		return fmt.Errorf("claude: spec.program.grok is set; use spec.program.claude")
	}
	if o := spec.Claude; o != nil && o.PermissionMode != "" {
		for _, m := range PermissionModes {
			if o.PermissionMode == m {
				return nil
			}
		}
		return fmt.Errorf("claude: permissionMode %q is not one of %s", o.PermissionMode, strings.Join(PermissionModes, ", "))
	}
	return nil
}

func (Program) Image(v1.ProgramSpec) string { return Image }

// Install is for images built from a Debian/Ubuntu base (images/agent-claude does the same).
func (Program) Install() []string {
	return []string{
		"apt-get update && apt-get install -y --no-install-recommends tmux ca-certificates curl git ripgrep procps",
		program.ToolchainsScript,
		"curl -fsSL https://claude.ai/install.sh | bash -s -- latest",
		`install -m 0755 "$(readlink -f "$HOME/.local/bin/claude")" /usr/local/bin/claude`,
	}
}

func (Program) SessionCommand(spec v1.ProgramSpec, name, id, prompt string) []string {
	return command(spec, name, prompt, "--session-id", id)
}

func (Program) ResumeCommand(spec v1.ProgramSpec, name, id, prompt string) []string {
	return command(spec, name, prompt, "--resume", id)
}

func command(spec v1.ProgramSpec, name, prompt string, conversation ...string) []string {
	cmd := append([]string{"claude", "--name", name}, conversation...)
	cmd = append(cmd, "--allowed-tools", program.PaneRule, "--append-system-prompt", program.Briefing(name))
	if o := spec.Claude; o != nil {
		if o.Model != "" {
			cmd = append(cmd, "--model", o.Model)
		}
		if o.Effort != "" {
			cmd = append(cmd, "--effort", o.Effort)
		}
		if o.PermissionMode != "" && o.PermissionMode != "default" {
			cmd = append(cmd, "--permission-mode", o.PermissionMode)
		}
	}
	if prompt != "" {
		cmd = append(cmd, "--", prompt)
	}
	return cmd
}

// RemoteControl turns on Remote Control for the session: `claude --remote-control[=name]` starts an
// interactive session that claude.ai/code and the Claude app can continue (program.Program).
func (Program) RemoteControl(spec v1.ProgramSpec, name string, cmd []string) ([]string, string, error) {
	out := []string{cmd[0], "--remote-control=" + name}
	return append(out, cmd[1:]...), "", nil
}

// Answer: the approval menu has "1. Yes" highlighted, so Enter approves; Esc is "No" in every
// Claude Code permission prompt. tmux key names, space separated.
func (Program) Answer(_ []string, approve bool) (string, error) {
	if approve {
		return "Enter", nil
	}
	return "Escape", nil
}

// Login: the long-lived token `claude setup-token` makes from a Claude subscription.
func (Program) Login() program.LoginDelivery {
	return program.LoginDelivery{Key: "token", Env: "CLAUDE_CODE_OAUTH_TOKEN"}
}

// LoginCheck reads only: the credentials file (Linux keeps the subscription login in
// ~/.claude/.credentials.json) or a token in the environment. `claude auth status` also exits 1
// when logged out, but it may talk to the server, so it is not used (E015).
func (Program) LoginCheck() []string {
	return []string{"sh", "-c", `[ -n "$CLAUDE_CODE_OAUTH_TOKEN" ] || [ -n "$ANTHROPIC_API_KEY" ] || [ -s "$HOME/.config/ask-shalom/login.env" ] || grep -qs '"refreshToken"' "${CLAUDE_CONFIG_DIR:-$HOME/.claude}/.credentials.json"`}
}

// LoginAsk is the prefix of every ask that means the program needs its owner to sign in.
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
	case has("Select login method") || has("Please run /login") || has("Invalid API key") ||
		has("OAuth token has expired") || has("Not logged in") ||
		has("Browser didn't open? Use the URL below to sign in") || has("Paste code here if prompted"):
		return v1.SessionNeedsYou, LoginAsk + " this agent is not signed in to Claude; sign in from the app"
	case has("Choose the text style"):
		return v1.SessionNeedsYou, "first run: pick a terminal theme (approve takes the default)"
	case has("Do you trust the files in this folder") || has("Yes, proceed"):
		return v1.SessionNeedsYou, "trust this folder?"
	}
	if i := last(lines, func(l string) bool {
		return strings.Contains(l, "Do you want to") || strings.Contains(l, "Would you like to")
	}); i >= 0 && hasMenu(lines[i:]) {
		return v1.SessionNeedsYou, ask(lines, i)
	}
	if has("esc to interrupt") || has("ctrl+c to interrupt") {
		return v1.SessionRunning, ""
	}
	if i := last(lines, isResponse); i >= 0 {
		if j := last(lines, func(l string) bool { return strings.Contains(l, "API Error") }); j >= i {
			return v1.SessionFailed, clean(lines[j])
		}
		return v1.SessionDone, ""
	}
	return v1.SessionIdle, ""
}

// isResponse: Claude Code marks each message and tool call with ⏺ (● on some terminals).
func isResponse(l string) bool {
	t := strings.TrimSpace(l)
	return strings.HasPrefix(t, "⏺") || strings.HasPrefix(t, "●")
}

func hasMenu(lines []string) bool {
	for _, l := range lines {
		if strings.Contains(l, "1. Yes") || strings.Contains(l, "❯ Yes") {
			return true
		}
	}
	return false
}

// ask is the question and up to four lines above it (the command or file it is about).
func ask(lines []string, q int) string {
	var parts []string
	for i := max(0, q-4); i <= q; i++ {
		if c := clean(lines[i]); c != "" {
			parts = append(parts, c)
		}
	}
	return strings.Join(parts, " · ")
}

func clean(l string) string {
	return strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "│╭╮╰╯─"))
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
