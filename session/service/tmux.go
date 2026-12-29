package service

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dlebee/ask-shalom-poc/files"
	"github.com/dlebee/ask-shalom-poc/program"
)

// Tmux runs tmux against one server socket. On Kevaso (and in local mode) the service owns that
// server; on Kubernetes the agent container keeps it (`keeper`) and the sidecar reaches it through
// the socket on a shared emptyDir (E006), so sessions always run in the agent container.
type Tmux struct {
	Socket string
}

// KeeperSession keeps the server alive with no agent sessions and is never listed.
const KeeperSession = "_ask-shalom"

// Options set on every server: keep dead panes to read their exit status, keep long history.
var serverOptions = [][]string{
	{"set-option", "-g", "remain-on-exit", "on"},
	{"set-option", "-g", "history-limit", "50000"},
	{"set-option", "-g", "default-terminal", "tmux-256color"},
}

func (t Tmux) run(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tmux", append([]string{"-S", t.Socket}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("tmux %s: %v: %s", args[0], err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// Running says whether the server answers.
func (t Tmux) Running(ctx context.Context) bool {
	_, err := t.run(ctx, "has-session", "-t", "="+KeeperSession)
	return err == nil
}

// EnsureServer starts the server (with its keeper session) if it isn't running.
func (t Tmux) EnsureServer(ctx context.Context) error {
	if t.Running(ctx) {
		return nil
	}
	if _, err := t.run(ctx, "-f", "/dev/null", "new-session", "-d", "-s", KeeperSession, "-x", "80", "-y", "24", "sleep infinity"); err != nil {
		return err
	}
	for _, o := range serverOptions {
		if _, err := t.run(ctx, o...); err != nil {
			return err
		}
	}
	return nil
}

type tmuxSession struct {
	Note       string // the agent's own, with Progress
	Progress   *int
	Page       string // an HTML file it shows, absolute
	Told       string // program.BriefingID when its program was started
	Pick       string // the session's own model, as pickText has it
	Workspace  string // "" is session.DefaultWorkspace
	Dir        string // its folder
	Name       string
	ID         string // the program's session id; "" for sessions started before ids
	Created    time.Time
	Title      string
	Dead       bool
	DeadStatus int
}

const listFormat = "#{session_name}\t#{session_created}\t#{@ask_shalom}\t#{@ask_shalom_title}\t#{pane_dead}\t#{pane_dead_status}\t#{@ask_shalom_id}\t#{@ask_shalom_started}\t#{@ask_shalom_pick}\t#{@ask_shalom_percent}\t#{@ask_shalom_told}\t#{@ask_shalom_page}\t#{@ask_shalom_workspace}\t#{@ask_shalom_dir}\t#{@ask_shalom_note}"

// List returns the sessions this service started (marked @ask_shalom).
func (t Tmux) List(ctx context.Context) ([]tmuxSession, error) {
	out, err := t.run(ctx, "list-sessions", "-F", listFormat)
	if err != nil {
		if strings.Contains(err.Error(), "no server running") || strings.Contains(err.Error(), "No such file") {
			return nil, nil
		}
		return nil, err
	}
	var res []tmuxSession
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		f := strings.SplitN(line, "\t", 15) // the note last: it is the agent's own words
		if len(f) < 15 || f[2] != "1" {
			continue
		}
		created, _ := strconv.ParseInt(f[1], 10, 64)
		if first, err := strconv.ParseInt(f[7], 10, 64); err == nil { // before a restart brought it back
			created = first
		}
		st, _ := strconv.Atoi(f[5])
		res = append(res, tmuxSession{Name: f[0], Created: time.Unix(created, 0).UTC(), Title: f[3], Dead: f[4] == "1", DeadStatus: st, ID: f[6], Pick: f[8], Note: note(f[14]), Progress: percent(f[9]), Told: f[10], Page: page(f[11]), Workspace: f[12], Dir: f[13]})
	}
	return res, nil
}

// note is an agent's status line, fit to show: one line, not long, nothing that isn't text.
func note(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r == utf8.RuneError || unicode.Is(unicode.C, r) && r != '\u200d' {
			return ' '
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > 160 {
		s = string(r[:159]) + "…"
	}
	return s
}

// page is a path the app can show; the agent could write anything there.
func page(s string) string {
	if !path.IsAbs(s) || files.Kind(s) != "page" || files.Secret(s) || strings.ContainsFunc(s, unicode.IsControl) {
		return ""
	}
	return s
}

func percent(s string) *int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 100 {
		return nil
	}
	return &n
}

// New starts a session running command (a shell string) in dir.
func (t Tmux) New(ctx context.Context, s tmuxSession, dir, command string) error {
	name := s.Name
	args := []string{"new-session", "-d", "-s", name, "-x", "140", "-y", "45", "-c", dir}
	args = append(args, "-e", "SHALOM_SESSION="+name)
	// remain-on-exit is set server-wide (serverOptions), so a finished program's pane stays readable.
	args = append(args, command, ";", "set-option", "-t", "="+name+":", "@ask_shalom", "1",
		";", "set-option", "-t", "="+name+":", "@ask_shalom_title", s.Title,
		";", "set-option", "-t", "="+name+":", "@ask_shalom_id", s.ID,
		";", "set-option", "-t", "="+name+":", "@ask_shalom_started", strconv.FormatInt(s.Created.Unix(), 10),
		";", "set-option", "-t", "="+name+":", "@ask_shalom_pick", s.Pick,
		";", "set-option", "-t", "="+name+":", "@ask_shalom_page", s.Page,
		";", "set-option", "-t", "="+name+":", "@ask_shalom_workspace", s.Workspace,
		";", "set-option", "-t", "="+name+":", "@ask_shalom_dir", s.Dir,
		";", "set-option", "-t", "="+name+":", "@ask_shalom_told", program.BriefingID())
	_, err := t.run(ctx, args...)
	return err
}

// SetPick notes the model a session now uses.
func (t Tmux) SetPick(ctx context.Context, name, pick string) error {
	_, err := t.run(ctx, "set-option", "-t", "="+name+":", "@ask_shalom_pick", pick)
	return err
}

// SendText types text literally, then presses Enter on its own, so TUIs don't take the Enter as part
// of a paste.
func (t Tmux) SendText(ctx context.Context, name, text string) error {
	if _, err := t.run(ctx, "send-keys", "-t", "="+name+":", "-l", text); err != nil {
		return err
	}
	time.Sleep(150 * time.Millisecond)
	_, err := t.run(ctx, "send-keys", "-t", "="+name+":", "Enter")
	return err
}

// SendKeys sends tmux key names (e.g. "Enter", "Escape", "y").
func (t Tmux) SendKeys(ctx context.Context, name string, keys ...string) error {
	_, err := t.run(ctx, append([]string{"send-keys", "-t", "=" + name + ":"}, keys...)...)
	return err
}

// Capture returns the visible screen plus up to history lines above it, trailing blanks removed.
func (t Tmux) Capture(ctx context.Context, name string, history int) ([]string, error) {
	out, err := t.run(ctx, "capture-pane", "-p", "-J", "-t", "="+name+":", "-S", strconv.Itoa(-history))
	if err != nil {
		return nil, err
	}
	return screenLines(out), nil
}

// screenLines cuts a screen into lines without the empty end. Claude Code draws with spaces that don't
// break (after ❯ and ⎿): they are plain ones here, so nothing that reads a screen has to know.
func screenLines(out string) []string {
	lines := strings.Split(strings.TrimRight(strings.ReplaceAll(out, "\u00a0", " "), "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// SetMark and Mark keep a value on the tmux server, which both containers of a pod reach.
func (t Tmux) SetMark(ctx context.Context, option, value string) error {
	_, err := t.run(ctx, "set-option", "-s", option, value)
	return err
}

func (t Tmux) Mark(ctx context.Context, option string) string {
	out, err := t.run(ctx, "show-options", "-s", "-q", "-v", option)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// Respawn restarts a session's program: with command, or if empty with the one it was started with.
func (t Tmux) Respawn(ctx context.Context, name, command string) error {
	args := []string{"respawn-pane", "-k", "-t", "=" + name + ":"}
	if command != "" {
		args = append(args, command)
	}
	args = append(args, ";", "set-option", "-t", "="+name+":", "@ask_shalom_told", program.BriefingID())
	_, err := t.run(ctx, args...)
	return err
}

func (t Tmux) Kill(ctx context.Context, name string) error {
	_, err := t.run(ctx, "kill-session", "-t", "="+name)
	return err
}

// Shell runs a command where the tmux server runs (the agent container, even from the sidecar) and
// returns its exit code.
func (t Tmux) Shell(ctx context.Context, argv []string) (int, string, error) {
	out, err := t.run(ctx, "run-shell", "-t", "="+KeeperSession, strings.ReplaceAll(Quote(argv), "#", "##")+` 2>&1; echo "ask-shalom-rc=$?"`) // tmux reads #S and such as its own
	if err != nil {
		return -1, out, err
	}
	out = strings.TrimSpace(out)
	i := strings.LastIndex(out, "ask-shalom-rc=")
	if i < 0 {
		return -1, out, fmt.Errorf("run-shell: no exit code in %q", out)
	}
	rc, _ := strconv.Atoi(strings.TrimSpace(out[i+len("ask-shalom-rc="):]))
	return rc, strings.TrimSpace(out[:i]), nil
}

// Quote makes a POSIX shell command line from argv.
func Quote(argv []string) string {
	q := make([]string, len(argv))
	for i, a := range argv {
		if a != "" && strings.Trim(a, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./=:,@%+") == "" {
			q[i] = a
			continue
		}
		q[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(q, " ")
}
