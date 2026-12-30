package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dlebee/ask-shalom-poc/session"
)

// What Claude's auto mode stopped can be allowed from here, the way "don't ask again" does it in Claude Code: with
// a rule in the project's own .claude/settings.local.json, which sessions that are open read again by themselves.
// The rule is made from what was stopped, never from words that came from anywhere else, and only the user's press
// in the app adds one: Shalom has no tool for it.

// Allow implements target.Allower.
func (c *client) Allow(ctx context.Context, name, message string, alike bool) ([]string, error) {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return nil, err
	}
	chat, err := c.c.talk.read(transcript(c.c.home, r.id))
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(chat.Messages, func(m session.Message) bool { return m.ID == message && m.Blocked != nil })
	if i < 0 {
		return nil, errors.New("that is no longer in the conversation")
	}
	rules := chat.Messages[i].Blocked.Only
	if alike {
		rules = chat.Messages[i].Blocked.Alike
	}
	if len(rules) == 0 {
		return nil, errors.New("this can't be put in a rule: approve it in Claude")
	}
	return rules, addRules(r.dir, rules)
}

// Folder implements target.Folders.
func (c *client) Folder(ctx context.Context, name string) (string, error) {
	r, err := c.c.find(ctx, name)
	return r.cwd, err
}

// allowed says which of the stopped ones the project allows by now, on a copy.
func allowed(chat session.Chat, dir string) session.Chat {
	var have []string
	read := false
	msgs := slices.Clone(chat.Messages)
	for i, m := range msgs {
		if m.Blocked == nil {
			continue
		}
		if !read {
			_, have, _ = readRules(rulesFile(dir))
			read = true
		}
		in := func(rules []string) bool {
			return len(rules) > 0 && !slices.ContainsFunc(rules, func(r string) bool { return !slices.Contains(have, r) })
		}
		b := *m.Blocked
		b.Allowed = in(b.Only) || in(b.Alike)
		msgs[i].Blocked = &b
	}
	chat.Messages = msgs
	return chat
}

func rulesFile(dir string) string { return filepath.Join(dir, ".claude", "settings.local.json") }

// readRules is all of a settings file and its allow rules. One that isn't there is empty.
func readRules(file string) (all map[string]json.RawMessage, allow []string, err error) {
	all = map[string]json.RawMessage{}
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return all, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return all, nil, nil
	}
	var p struct {
		Permissions struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}
	if json.Unmarshal(b, &all) != nil || all == nil || json.Unmarshal(b, &p) != nil {
		return nil, nil, fmt.Errorf("%s isn't valid, so nothing was changed in it", file)
	}
	return all, p.Permissions.Allow, nil
}

// addRules adds to what is there and leaves the rest as it is.
func addRules(dir string, rules []string) error {
	file := rulesFile(dir)
	if at, err := filepath.EvalSymlinks(file); err == nil {
		file = at
	}
	all, have, err := readRules(file)
	if err != nil {
		return err
	}
	n := len(have)
	for _, r := range rules {
		if !slices.Contains(have, r) {
			have = append(have, r)
		}
	}
	if len(have) == n {
		return nil
	}
	perms := map[string]json.RawMessage{}
	if p, ok := all["permissions"]; ok {
		if err := json.Unmarshal(p, &perms); err != nil || perms == nil {
			return fmt.Errorf("%s isn't valid, so nothing was changed in it", file)
		}
	}
	perms["allow"] = plain(have)
	all["permissions"] = plain(perms)
	var out bytes.Buffer
	if err := json.Indent(&out, plain(all), "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	keepOut(dir)
	mode := os.FileMode(0o600)
	if st, err := os.Stat(file); err == nil {
		mode = st.Mode().Perm()
	}
	t, err := os.CreateTemp(filepath.Dir(file), ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(t.Name())
	_, err = t.Write(out.Bytes())
	if err = errors.Join(err, t.Chmod(mode), t.Close()); err != nil {
		return err
	}
	return os.Rename(t.Name(), file)
}

// plain is JSON with <, > and & as they are.
func plain(v any) json.RawMessage {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return bytes.TrimSpace(b.Bytes())
}

// keepOut has git leave the file alone, in this clone only: it is the user's, not the project's.
func keepOut(dir string) {
	const file = ".claude/settings.local.json"
	at := filepath.Join(dir, ".git", "info")
	if st, err := os.Stat(filepath.Join(dir, ".git")); err != nil || !st.IsDir() {
		return
	}
	if exec.Command("git", "-C", dir, "check-ignore", "-q", file).Run() == nil {
		return
	}
	if os.MkdirAll(at, 0o755) != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(at, "exclude"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = f.WriteString("\n" + file + "\n")
	_ = f.Close()
}

var why = regexp.MustCompile(`Reason: \[([^\]\n]{1,80})\]`)

// blocked is what auto mode stopped, with the rules that would let it through.
func blocked(tool string, in map[string]any, result string) *session.Blocked {
	b := &session.Blocked{Tool: tool}
	if m := why.FindStringSubmatch(result); m != nil {
		b.Reason = m[1]
	}
	switch {
	case tool == "Bash":
		b.Command, _ = in["command"].(string)
		b.Only, b.Alike = rulesFor(b.Command)
	case mcpTool.MatchString(tool):
		b.Alike = []string{tool}
	}
	return b
}

var mcpTool = regexp.MustCompile(`^mcp__[\w-]+__[\w-]+$`)

// Commands that only look, or go to a folder: Claude Code doesn't need a rule for them.
var looks = []string{"cd", "echo", "ls", "cat", "head", "tail", "grep", "wc", "pwd", "true", "sleep"}

// alike is how many words say what a command does, for programs where the first words do. Not for ones that run
// whatever they are given.
var alike = map[string]int{"git": 2, "gh": 3, "kubectl": 2, "kvo": 2, "kvoadm": 2, "helm": 2}

// Of those, the ones that do run anything, or that can do anything.
var anything = regexp.MustCompile(`^(?:kubectl|kvo|kvoadm) (?:exec|run|debug|ssh|cp)$|^git (?:config|bisect|rebase|submodule|filter-branch)$|^gh (?:api|alias|extension|codespace|auth|secret)\b`)

var word = regexp.MustCompile(`^[a-z][a-z-]*$`)

// rulesFor is what would let a command through: itself, and any like it. Claude Code looks at each part of a
// command by itself, so there is a rule for each. None when the command can't be taken apart for sure.
func rulesFor(command string) (only, like []string) {
	parts, ok := split(command)
	if !ok {
		return nil, nil
	}
	canLike := true
	for _, p := range parts {
		w := strings.Fields(p)
		if slices.Contains(looks, w[0]) {
			continue
		}
		only = append(only, "Bash("+p+")")
		n := alike[w[0]]
		if n == 0 || len(w) < n || slices.ContainsFunc(w[:n], func(s string) bool { return !word.MatchString(s) }) ||
			anything.MatchString(strings.Join(w[:n], " ")) {
			canLike = false
			continue
		}
		if r := "Bash(" + strings.Join(w[:n], " ") + " *)"; !slices.Contains(like, r) {
			like = append(like, r)
		}
	}
	if !canLike {
		like = nil
	}
	return only, like
}

// split takes a command line apart at &&, ||, ;, | and line ends. Not ok for anything it would have to run or
// expand to know (substitutions, loops, here documents), and for what means something else in a rule.
func split(command string) (parts []string, ok bool) {
	if len(command) > 2000 || strings.ContainsAny(command, "*`()\\<") || strings.Contains(command, "${") {
		return nil, false
	}
	var quote rune
	var now strings.Builder
	end := func() {
		if s := strings.TrimSpace(now.String()); s != "" {
			parts = append(parts, s)
		}
		now.Reset()
	}
	rs := []rune(strings.TrimSpace(command))
	for i, r := range rs {
		switch {
		case quote != 0:
			if r == '\n' {
				return nil, false
			}
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		case r == '&' && i > 0 && rs[i-1] == '>': // 2>&1
		case r == '&' || r == '|' || r == ';' || r == '\n':
			end()
			continue
		}
		now.WriteRune(r)
	}
	end()
	if quote != 0 || len(parts) == 0 {
		return nil, false
	}
	for i, p := range parts {
		p = strings.TrimSpace(strings.TrimSuffix(p, "2>&1"))
		f := strings.Fields(p)
		// Writing to a file, a loop or a variable set first: no rule for those.
		if len(f) == 0 || strings.Contains(p, ">") || strings.Contains(f[0], "=") ||
			slices.Contains([]string{"for", "while", "until", "if", "case", "do", "done", "then", "fi", "function", "{", "}", "!"}, f[0]) {
			return nil, false
		}
		parts[i] = p
	}
	return parts, true
}
