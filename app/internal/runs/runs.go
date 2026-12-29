// Package runs runs commands the user presses Run on, on this computer, in a terminal of their own with the user's
// shell and settings.
package runs

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

const (
	most = 256 << 10 // bytes of output kept, the last ones
	kept = 50        // runs remembered
)

// State is how a run stands.
type State struct {
	Output string `json:"output"`
	Over   bool   `json:"over"`
	Code   int    `json:"code"`             // once over; -1 when it was stopped
	Secret bool   `json:"secret,omitempty"` // it reads something it doesn't show, like a password
}

type run struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	tty  *os.File
	out  []byte
	cut  bool
	over bool
	code int
	quit bool
}

// All are the runs of the app.
type All struct {
	mu    sync.Mutex
	n     int
	byID  map[string]*run
	order []string
}

// Hidden finds what can't be seen in a command: control characters, and marks that make text read differently
// from what it is.
func Hidden(command string) bool {
	return strings.ContainsFunc(command, func(r rune) bool {
		return r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r))
	})
}

func shell() string {
	if s := os.Getenv("SHELL"); s != "" {
		return s
	}
	return "/bin/zsh"
}

// Start runs a command in dir, as it would in a new terminal there.
func (a *All) Start(dir, command string) (string, error) {
	if strings.TrimSpace(command) == "" {
		return "", errors.New("there is no command")
	}
	if Hidden(command) {
		return "", errors.New("this command has characters in it that can't be seen, so it isn't run: type it in a terminal instead")
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", fmt.Errorf("the session's folder isn't there: %s", dir)
	}
	cmd := exec.Command(shell(), "-l", "-i", "-c", command)
	cmd.Dir = dir
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "CLAUDE") && !strings.HasPrefix(e, "ASKSHALOM") && !strings.HasPrefix(e, "TERM=") && !strings.HasPrefix(e, "PWD=") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Env = append(cmd.Env, "TERM=dumb", "PAGER=cat", "GIT_PAGER=cat", "PWD="+dir)
	if os.Getenv("USER") == "" {
		if u, err := user.Current(); err == nil {
			cmd.Env = append(cmd.Env, "USER="+u.Username)
		}
	}
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 40, Cols: 120})
	if err != nil {
		return "", err
	}
	r := &run{cmd: cmd, tty: tty}
	go r.read()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.byID == nil {
		a.byID = map[string]*run{}
	}
	a.n++
	id := fmt.Sprintf("run-%d", a.n)
	a.byID[id] = r
	a.order = append(a.order, id)
	for i := 0; len(a.order) > kept && i < len(a.order); {
		if old := a.byID[a.order[i]]; old.state().Over {
			delete(a.byID, a.order[i])
			a.order = append(a.order[:i], a.order[i+1:]...)
		} else {
			i++
		}
	}
	return id, nil
}

func (r *run) read() {
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 32<<10)
		for {
			n, err := r.tty.Read(buf)
			r.mu.Lock()
			r.out = append(r.out, buf[:n]...)
			if len(r.out) > most {
				r.out, r.cut = append([]byte(nil), r.out[len(r.out)-most:]...), true
			}
			r.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	err := r.cmd.Wait()
	select { // what it left in the background may keep the terminal open
	case <-done:
	case <-time.After(500 * time.Millisecond):
	}
	r.mu.Lock()
	r.over = true
	if err != nil || r.quit {
		r.code = -1
		var x *exec.ExitError
		if errors.As(err, &x) && !r.quit {
			r.code = x.ExitCode()
		}
	}
	r.mu.Unlock()
	_ = r.tty.Close()
}

func (r *run) state() State {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := State{Output: Plain(string(r.out)), Over: r.over, Code: r.code}
	if r.cut {
		s.Output = "…\n" + s.Output
	}
	if !r.over {
		if t, err := unix.IoctlGetTermios(int(r.tty.Fd()), unix.TIOCGETA); err == nil {
			s.Secret = t.Lflag&unix.ECHO == 0 && t.Lflag&unix.ICANON != 0
		}
	}
	return s
}

func (a *All) get(id string) (*run, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r := a.byID[id]; r != nil {
		return r, nil
	}
	return nil, errors.New("that run is gone")
}

func (a *All) State(id string) (State, error) {
	r, err := a.get(id)
	if err != nil {
		return State{}, err
	}
	return r.state(), nil
}

// Type answers what the command asks.
func (a *All) Type(id, text string) error {
	r, err := a.get(id)
	if err != nil {
		return err
	}
	if r.state().Over {
		return errors.New("it's over")
	}
	_, err = r.tty.WriteString(text + "\n")
	return err
}

// Stop closes its terminal: the shell first, so it doesn't go on with what comes after, and Ctrl+C for what runs.
func (a *All) Stop(id string) error {
	r, err := a.get(id)
	if err != nil || r.state().Over {
		return err
	}
	r.mu.Lock()
	r.quit = true
	r.mu.Unlock()
	_ = syscall.Kill(r.cmd.Process.Pid, syscall.SIGHUP)
	_, _ = r.tty.Write([]byte{3})
	go func() {
		for range 20 {
			time.Sleep(100 * time.Millisecond)
			if r.state().Over {
				return
			}
		}
		_ = syscall.Kill(-r.cmd.Process.Pid, syscall.SIGHUP)
		time.Sleep(time.Second)
		if !r.state().Over {
			_ = syscall.Kill(-r.cmd.Process.Pid, syscall.SIGKILL)
		}
	}()
	return nil
}

// Close ends all of them.
func (a *All) Close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, r := range a.byID {
		if !r.state().Over {
			_ = syscall.Kill(-r.cmd.Process.Pid, syscall.SIGHUP)
		}
	}
}

var escapes = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_=>])|[\x00-\x07\x0b\x0c\x0e-\x1a\x1c-\x1f]`)

// Plain is what a terminal's output reads like, without colors and with lines written over as they were last.
func Plain(s string) string {
	s = strings.ToValidUTF8(escapes.ReplaceAllString(strings.ReplaceAll(s, "\r\n", "\n"), ""), "")
	ls := strings.Split(s, "\n")
	for i, l := range ls {
		l = strings.TrimRight(l, "\r")
		ls[i] = l[strings.LastIndex(l, "\r")+1:]
	}
	return strings.Trim(strings.ReplaceAll(strings.Join(ls, "\n"), "\b", ""), "\n")
}
