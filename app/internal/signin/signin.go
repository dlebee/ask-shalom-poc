// Package signin signs in to an agent program's account on the owner's own machine, with the program's
// official CLI in a throwaway home, and hands back the login. It never reads or changes a login the
// owner already has here, and keeps no copy.
package signin

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/creack/pty"

	"github.com/dlebee/ask-shalom-poc/shalom/cli"
)

// Phases, in order.
const (
	Preparing = "preparing" // getting the program's CLI, first time only
	Browser   = "browser"   // the owner signs in in the browser
	Saving    = "saving"    // the login goes to the target
	Done      = "done"
	Failed    = "failed"
)

type Options struct {
	// Tools is where a missing CLI is installed: the app's own folder.
	Tools string
	// Open shows a page in the owner's browser.
	Open  func(url string) error
	Phase func(phase string)
}

// Run signs in for a program kind and returns the login for the target's secret.
func Run(ctx context.Context, kind string, o Options) ([]byte, error) {
	home, err := os.MkdirTemp("", "ask-shalom-signin-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(home)
	switch kind {
	case "grok":
		return grok(ctx, home, o)
	case "claude":
		return claude(ctx, home, o)
	}
	return nil, fmt.Errorf("Ask Shalom can't sign in to %q yet", kind)
}

// ---- Grok Build ----

// GrokHere is Grok Build's own program on this computer: the user's, else the app's copy. "": there is none.
func GrokHere() string {
	if p, err := cli.Find("grok"); err == nil {
		return p
	}
	if dir, err := os.UserConfigDir(); err == nil {
		p := filepath.Join(dir, "Ask Shalom", "tools", "grok", ".grok", "bin", "grok")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func grok(ctx context.Context, home string, o Options) ([]byte, error) {
	bin := filepath.Join(o.Tools, "grok", ".grok", "bin", "grok")
	if _, err := os.Stat(bin); err != nil {
		o.Phase(Preparing)
		if err := installGrok(ctx, filepath.Join(o.Tools, "grok")); err != nil {
			return nil, fmt.Errorf("getting Grok Build: %w", err)
		}
	}
	cmd := exec.CommandContext(ctx, bin, "login")
	// It opens the page itself too, unless told not to: that made two tabs.
	cmd.Env = env("HOME="+home, "GROK_HOME="+filepath.Join(home, ".grok"), "GROK_REMOTE_CONTROL=0", "NO_OPEN_BROWSER=1")
	group(cmd)
	out, w := io.Pipe()
	cmd.Stdout, cmd.Stderr = w, w
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	last := make(chan string, 1)
	go func() {
		var l string
		opened := false
		sc := bufio.NewScanner(out)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			t := strings.TrimSpace(sc.Text())
			if t == "" {
				continue
			}
			if u := signInURL(t); u != "" {
				if !opened {
					opened = true
					o.Phase(Browser)
					_ = o.Open(u)
				}
				continue // links carry one-time codes: never in an error
			}
			l = t
		}
		last <- l
	}()
	err := cmd.Wait()
	w.Close()
	msg := <-last
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("Grok Build sign-in: %s", msg)
	}
	b, err := os.ReadFile(filepath.Join(home, ".grok", "auth.json"))
	if err != nil {
		return nil, errors.New("Grok Build signed in but left no login file")
	}
	return b, nil
}

// installGrok runs Grok's official installer (it checks the download's SHA-256) with a home of its
// own, so nothing outside the app's folder changes.
func installGrok(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://x.ai/cli/unified/install.sh", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("installer: %s", resp.Status)
	}
	script, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "/bin/bash", "-s")
	cmd.Stdin = bytes.NewReader(script)
	cmd.Env = env("HOME="+dir, "GROK_HOME="+filepath.Join(dir, ".grok"))
	group(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		return errors.New(lines[len(lines)-1])
	}
	return nil
}

// ---- Claude Code ----

var claudeToken = regexp.MustCompile(`sk-ant-oat[0-9]{2}-[A-Za-z0-9_-]{40,}`)

// claude runs `claude setup-token`, which makes a long-lived token from the owner's Claude
// subscription. It opens the browser itself and only runs in a terminal, so it gets one.
func claude(ctx context.Context, home string, o Options) ([]byte, error) {
	bin, err := lookPath("claude")
	if err != nil {
		return nil, errors.New("Claude Code isn't installed on this Mac; install it from claude.com/code, then sign in again")
	}
	cmd := exec.CommandContext(ctx, bin, "setup-token")
	cmd.Env = env("CLAUDE_CONFIG_DIR="+filepath.Join(home, ".claude"), "TERM=xterm-256color")
	cmd.Dir = home
	// Wide, so the token is on one line.
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 50, Cols: 1000})
	if err != nil {
		return nil, err
	}
	defer tty.Close()
	stop := context.AfterFunc(ctx, func() { _ = cmd.Process.Kill(); tty.Close() })
	defer stop()
	o.Phase(Browser)
	var seen []byte
	buf := make([]byte, 32<<10)
	for {
		n, err := tty.Read(buf)
		seen = append(seen, buf[:n]...)
		if err != nil {
			break
		}
		if claudeToken.Match(seen) {
			// The rest of the screen, so a token split over two reads is whole.
			_ = tty.SetReadDeadline(time.Now().Add(time.Second))
		}
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if tok := claudeToken.Find(seen); tok != nil {
		return tok, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, errors.New("Claude ended without giving a token; try signing in again")
}

// ---- helpers ----

var urlRE = regexp.MustCompile(`https://\S+`)

// signInHosts are the only sites a sign-in may open.
var signInHosts = []string{"cursor.com", "x.ai", "grok.com"}

func signInURL(line string) string {
	s := urlRE.FindString(line)
	u, err := url.Parse(s)
	if s == "" || err != nil {
		return ""
	}
	if slices.ContainsFunc(signInHosts, func(h string) bool { return u.Hostname() == h || strings.HasSuffix(u.Hostname(), "."+h) }) {
		return s
	}
	return ""
}

// env is this process's environment without anything that would sign in by itself.
func env(set ...string) []string {
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GROK_") || strings.HasPrefix(k, "XAI_") || strings.HasPrefix(k, "CURSOR_") ||
			strings.HasPrefix(k, "ANTHROPIC_") || strings.HasPrefix(k, "CLAUDE") ||
			slices.ContainsFunc(set, func(s string) bool { return strings.HasPrefix(s, k+"=") }) {
			continue
		}
		out = append(out, kv)
	}
	return append(out, set...)
}

// lookPath also looks where CLIs install themselves: an app opened from the Dock has a bare PATH.
func lookPath(name string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	for _, d := range []string{filepath.Join(home, ".local/bin"), "/opt/homebrew/bin", "/usr/local/bin"} {
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", exec.ErrNotFound
}

// group makes cancelling take the whole process group (the CLIs start helpers).
func group(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 3 * time.Second
}
