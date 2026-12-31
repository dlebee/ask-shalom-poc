// Package runs runs commands the user presses Run on, on this computer, in a terminal of their own with the user's
// shell and settings.
package runs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"slices"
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

// Chunk is what a run wrote since the last one, as it is, and how it stands.
type Chunk struct {
	Data []byte `json:"data"`
	At   int64  `json:"at"` // where the next one starts
	Over bool   `json:"over"`
	Code int    `json:"code"` // once over; -1 when it was stopped
}

type run struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	tty  *os.File
	out  []byte
	gone int64         // bytes before out that aren't kept anymore
	news chan struct{} // closed when there is something new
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
func (a *All) Start(dir, command string, cols, rows int) (string, error) {
	if strings.TrimSpace(command) == "" {
		return "", errors.New("there is no command")
	}
	if Hidden(command) {
		return "", errors.New("this command has characters in it that can't be seen, so it isn't run: type it in a terminal instead")
	}
	return a.start(dir, exec.Command(shell(), "-l", "-i", "-c", command), cols, rows)
}

// Shell opens the user's shell in dir, as a new terminal window would.
func (a *All) Shell(dir string, cols, rows int) (string, error) {
	return a.start(dir, exec.Command(shell(), "-l"), cols, rows)
}

func (a *All) start(dir string, cmd *exec.Cmd, cols, rows int) (string, error) {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", fmt.Errorf("the session's folder isn't there: %s", dir)
	}
	cmd.Dir = dir
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "CLAUDE") && !strings.HasPrefix(e, "ASKSHALOM") && !strings.HasPrefix(e, "TERM=") && !strings.HasPrefix(e, "PWD=") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Env = append(cmd.Env, "TERM=xterm-256color", "COLORTERM=truecolor", "PWD="+dir)
	if os.Getenv("USER") == "" {
		if u, err := user.Current(); err == nil {
			cmd.Env = append(cmd.Env, "USER="+u.Username)
		}
	}
	tty, err := pty.StartWithSize(cmd, winsize(cols, rows))
	if err != nil {
		return "", err
	}
	r := &run{cmd: cmd, tty: tty, news: make(chan struct{})}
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
		if old := a.byID[a.order[i]]; old.ended() {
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
				r.gone += int64(len(r.out) - most)
				r.out = append([]byte(nil), r.out[len(r.out)-most:]...)
			}
			r.tell()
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
	r.tell()
	_ = r.tty.Close()
	r.mu.Unlock()
}

// tell is for who waits in Read. r.mu is held.
func (r *run) tell() {
	close(r.news)
	r.news = make(chan struct{})
}

func (r *run) ended() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.over
}

// winsize is a terminal's size, within reason.
func winsize(cols, rows int) *pty.Winsize {
	return &pty.Winsize{Cols: uint16(min(max(cols, 20), 500)), Rows: uint16(min(max(rows, 4), 200))}
}

func (a *All) get(id string) (*run, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r := a.byID[id]; r != nil {
		return r, nil
	}
	return nil, errors.New("that run is gone")
}

// patience is how long Read waits for something new.
const patience = 20 * time.Second

// Read gives what came from there on, 0 being the start, once there is any or it is over.
func (a *All) Read(ctx context.Context, id string, from int64) (Chunk, error) {
	r, err := a.get(id)
	if err != nil {
		return Chunk{}, err
	}
	enough := time.After(patience)
	for waited := false; ; {
		r.mu.Lock()
		at, news := r.gone+int64(len(r.out)), r.news
		if from = max(from, r.gone); from < at || r.over || waited {
			c := Chunk{Data: slices.Clone(r.out[min(from, at)-r.gone:]), At: at, Over: r.over, Code: r.code}
			r.mu.Unlock()
			return c, nil
		}
		r.mu.Unlock()
		select {
		case <-news:
		case <-enough:
			waited = true
		case <-ctx.Done():
			return Chunk{}, ctx.Err()
		}
	}
}

// PID is its process, 0 when it is gone.
func (a *All) PID(id string) int {
	if r, err := a.get(id); err == nil && !r.ended() {
		return r.cmd.Process.Pid
	}
	return 0
}

// Busy says whether something else than the shell itself is at work in a terminal.
func (a *All) Busy(id string) bool {
	r, err := a.get(id)
	if err != nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.over {
		return false
	}
	c, err := r.tty.SyscallConn()
	if err != nil {
		return false
	}
	busy := false
	_ = c.Control(func(fd uintptr) {
		front, err := unix.IoctlGetInt(int(fd), unix.TIOCGPGRP)
		busy = err == nil && front != r.cmd.Process.Pid
	})
	return busy
}

// Of is the run with that process, empty when there is none.
func (a *All) Of(pid int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, r := range a.byID {
		if r.cmd.Process.Pid == pid && !r.ended() {
			return id
		}
	}
	return ""
}

// Write is what the user types, key by key.
func (a *All) Write(id, keys string) error {
	r, err := a.get(id)
	if err != nil {
		return err
	}
	if r.ended() {
		return errors.New("it's over")
	}
	_, err = r.tty.WriteString(keys)
	return err
}

// Resize tells it how large its terminal is on the screen.
func (a *All) Resize(id string, cols, rows int) error {
	r, err := a.get(id)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.over {
		return nil
	}
	return pty.Setsize(r.tty, winsize(cols, rows))
}

// Stop closes its terminal: the shell first, so it doesn't go on with what comes after, and Ctrl+C for what runs.
func (a *All) Stop(id string) error {
	r, err := a.get(id)
	if err != nil || r.ended() {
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
			if r.ended() {
				return
			}
		}
		_ = syscall.Kill(-r.cmd.Process.Pid, syscall.SIGHUP)
		time.Sleep(time.Second)
		if !r.ended() {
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
		if !r.ended() {
			_ = syscall.Kill(-r.cmd.Process.Pid, syscall.SIGHUP)
		}
	}
}
