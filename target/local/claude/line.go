package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The line to a Claude Code that Ask Shalom started outlives the app: when the app is closed or restarted, Claude goes on, and
// the app takes the line up again (rejoin). For that each has a folder, private to the owner and gone when it is done: "in" is
// a named pipe, "out" what it says, "said" what it was told, "run.json" which processes they are.
//
// Between that pipe and Claude is a relay, /bin/cat. It has both ends of the pipe open, so it goes on when the app is gone,
// and once it is ended Claude ends too, after what it is doing: on macOS a program isn't always told that nobody has a named pipe
// open any more, but it is with an ordinary one.

const relay = "/bin/cat"

type lineFile struct {
	PID   int `json:"pid"`
	Relay int `json:"relay"`
}

func (c *claude) linesDir() string { return filepath.Join(filepath.Dir(c.done), "lines") }

// line writes to it, and keeps what it wrote.
type line struct {
	in, said *os.File
	relay    int
}

func (l *line) Write(b []byte) (int, error) {
	if _, err := l.said.Write(b); err != nil {
		return 0, err
	}
	return l.in.Write(b)
}

func (l *line) Close() error {
	letGo(l.relay)
	return errors.Join(l.in.Close(), l.said.Close())
}

// letGo ends a relay, if that is what the process still is.
func letGo(pid int) {
	if pid <= 1 {
		return
	}
	if out, err := exec.Command("/bin/ps", "-o", "args=", "-p", strconv.Itoa(pid)).Output(); err == nil && strings.TrimSpace(string(out)) == relay+" -u" {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
}

// connect starts cmd with a line in dir.
func connect(dir string, cmd *exec.Cmd) (*line, error) {
	if err := errors.Join(os.RemoveAll(dir), os.MkdirAll(dir, 0o700), syscall.Mkfifo(filepath.Join(dir, "in"), 0o600)); err != nil {
		return nil, err
	}
	fail := func(err error) (*line, error) {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	both, err := os.OpenFile(filepath.Join(dir, "in"), os.O_RDWR, 0)
	if err != nil {
		return fail(err)
	}
	defer both.Close()
	out, err := os.OpenFile(filepath.Join(dir, "out"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fail(err)
	}
	defer out.Close()
	theirs, ours, err := os.Pipe()
	if err != nil {
		return fail(err)
	}
	defer theirs.Close()
	defer ours.Close()
	l, err := openLine(dir)
	if err != nil {
		return fail(err)
	}
	pass := exec.Command(relay, "-u")
	pass.Stdin, pass.Stdout, pass.SysProcAttr = both, ours, &syscall.SysProcAttr{Setsid: true}
	if err := pass.Start(); err != nil {
		_ = l.Close()
		return fail(err)
	}
	l.relay = pass.Process.Pid
	go func() { _ = pass.Wait() }()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = theirs, out, out
	if err := cmd.Start(); err != nil {
		_ = l.Close()
		return fail(err)
	}
	b, _ := json.Marshal(lineFile{PID: cmd.Process.Pid, Relay: l.relay})
	_ = os.WriteFile(filepath.Join(dir, "run.json"), b, 0o600)
	return l, nil
}

func openLine(dir string) (*line, error) {
	in, err := os.OpenFile(filepath.Join(dir, "in"), os.O_WRONLY|syscall.O_NONBLOCK, 0) // not waiting for a reader that is gone
	if err != nil {
		return nil, err
	}
	if err := syscall.SetNonblock(int(in.Fd()), false); err != nil {
		_ = in.Close()
		return nil, err
	}
	said, err := os.OpenFile(filepath.Join(dir, "said"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		_ = in.Close()
		return nil, err
	}
	return &line{in: in, said: said}, nil
}

func readLineFile(dir string) (f lineFile, ok bool) {
	b, err := os.ReadFile(filepath.Join(dir, "run.json"))
	return f, err == nil && json.Unmarshal(b, &f) == nil && f.PID > 1
}

// follow hears what the process in dir says, until gone tells that it has ended.
func (h *host) follow(dir string, gone <-chan error) error {
	defer os.RemoveAll(dir)
	defer func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if !h.closed {
			h.closed = true
			_ = h.in.Close()
		}
	}()
	out, err := os.Open(filepath.Join(dir, "out"))
	if err != nil {
		return err
	}
	defer out.Close()
	var part []byte
	buf := make([]byte, 64<<10)
	read := func() {
		for {
			n, _ := out.Read(buf)
			if n == 0 {
				h.caughtUp()
				return
			}
			part = append(part, buf[:n]...)
			for {
				l, rest, ok := bytes.Cut(part, []byte("\n"))
				if !ok {
					break
				}
				h.hear(l)
				part = rest
			}
			part = append([]byte(nil), part...)
		}
	}
	for {
		select {
		case err := <-gone:
			read()
			h.hear(part)
			return h.outcome(err)
		case <-time.After(100 * time.Millisecond):
			read()
		}
	}
}

// takeUp is the run in dir, which the app started before it was closed. What was said meanwhile is heard first.
func takeUp(dir string, asks func([]ask)) (r run, err error) {
	f, ok := readLineFile(dir)
	if !ok || !alive(f.PID) {
		return r, errors.New("it has ended")
	}
	l, err := openLine(dir)
	if err != nil {
		return r, err
	}
	l.relay = f.Relay
	h := &host{in: l, asks: asks, past: true, unread: map[string]map[string]any{}, taking: map[string]string{}, replied: map[string]bool{}}
	said, err := os.Open(filepath.Join(dir, "said"))
	if err != nil {
		_ = l.in.Close()
		return r, err
	}
	defer said.Close()
	for in := bufio.NewReader(said); ; {
		b, err := in.ReadBytes('\n')
		h.recall(b)
		if err != nil {
			break
		}
	}
	gone := make(chan error, 1)
	go func() {
		for alive(f.PID) { // not a child of ours any more
			time.Sleep(200 * time.Millisecond)
		}
		gone <- nil
	}()
	r = h.run(f.PID, func() { _ = syscall.Kill(f.PID, syscall.SIGTERM) })
	r.wait = func() error { return h.follow(dir, gone) }
	return r, nil
}

// recall is for a line that was said before the app was restarted.
func (h *host) recall(b []byte) {
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return
	}
	text := func(in any, key string) string {
		x, _ := in.(map[string]any)
		s, _ := x[key].(string)
		return s
	}
	switch m["type"] {
	case "user":
		h.unread[text(m, "uuid")] = m
	case "control_response":
		h.replied[text(m["response"], "request_id")] = true
	case "control_request":
		if text(m["request"], "subtype") == remoteAsk {
			r, _ := m["request"].(map[string]any)
			h.reached, _ = r["enabled"].(bool)
		}
		if text(m["request"], "subtype") == "cancel_async_message" {
			h.taking[text(m, "request_id")] = text(m["request"], "message_uuid")
		}
	}
}

// caughtUp: all that was said while the app was closed has been heard. From here on it counts.
func (h *host) caughtUp() {
	h.mu.Lock()
	past, idle, open := h.past, h.idle, append([]ask(nil), h.open...)
	h.past = false
	h.mu.Unlock()
	if !past {
		return
	}
	h.asks(open)
	if idle {
		h.over()
	}
}

func (h *host) run(pid int, stop func()) run {
	return run{pid: pid, stop: stop, more: h.more, sooner: h.sooner, model: h.model, asks: h.mode, remote: h.remote, settle: h.settle}
}

// rejoin takes up the lines to the sessions in the list that the app was working on before it was restarted, and clears away
// those that have ended. c.mu is held.
func (c *claude) rejoin(list []listing) {
	dirs, _ := filepath.Glob(filepath.Join(c.linesDir(), "*"))
	for _, dir := range dirs {
		id := filepath.Base(dir)
		if c.turns[id].atWork() {
			continue
		}
		f, ok := readLineFile(dir)
		if !ok || !c.alive(f.PID) {
			letGo(f.Relay)
			_ = os.RemoveAll(dir)
			continue
		}
		for _, l := range list {
			if l.ID != id || l.PID != f.PID {
				continue
			}
			t := &turn{}
			run, err := takeUp(dir, c.asking(t))
			if err != nil {
				continue
			}
			var over func(error)
			recs := c.records()
			for _, rec := range recs {
				if up := recs[rec.Spawned.From]; rec.Claude == id && rec.own() && rec.Spawned.Wake == true && !rec.Told && up.Claude != "" {
					over = func(err error) { (&client{c: c}).report(up.Claude, id, rec.Title, err) }
				}
			}
			c.follow(id, t, run, over)
		}
	}
}

// own: it is one that Ask Shalom started, or took from a terminal. Claude Desktop doesn't know it.
func (r record) own() bool { return strings.HasPrefix(r.ID, forkIDs) }

// inTerminal: the process has a terminal window. Others are in an app, like an editor.
func (c *claude) inTerminal(pid int) bool {
	if pid <= 0 {
		return false
	}
	if has, ok := c.ttys[pid]; ok {
		return has
	}
	has := c.tty(pid)
	if len(c.ttys) > 500 {
		clear(c.ttys)
	}
	c.ttys[pid] = has
	return has
}

func tty(pid int) bool {
	out, err := exec.Command("/bin/ps", "-o", "tty=", "-p", strconv.Itoa(pid)).Output()
	s := strings.TrimSpace(string(out))
	return err == nil && s != "" && !strings.HasPrefix(s, "?")
}

// end asks a Claude Code to end, as closing its window does, and waits for it. Its conversation is on the disk.
func end(pid int) error {
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	for start := time.Now(); time.Since(start) < 8*time.Second; time.Sleep(50 * time.Millisecond) {
		if !alive(pid) {
			return nil
		}
	}
	return errors.New("Claude Code didn't end")
}
