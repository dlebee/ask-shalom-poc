// Package door is a local socket for the sessions that run on this computer. One can write on its pane, like agents elsewhere do
// with shalom-pane. And it can have a command run in a terminal inside the app, in front of the user, instead of opening a terminal window: for a password, or a Touch ID prompt that only shows for the app in
// front. The session calls a small script, which is this app's own program again, and that talks to the app here.
package door

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

// Ask is what a session wants run.
type Ask struct {
	Session string `json:"session"` // its name, as far as it is known
	Dir     string `json:"dir"`
	Command string `json:"command,omitempty"`
	// ID is what Claude calls the session; Pane what it writes there, instead of a command.
	ID    string            `json:"id,omitempty"`
	Pane  *session.PaneNews `json:"pane,omitempty"`
	Fork  *Fork             `json:"fork,omitempty"`  // or a fork of it to start
	Other *Other            `json:"other,omitempty"` // or another session to write to
}

// Said is a part of what came of it. The last one has Over.
type Said struct {
	Output []byte `json:"output,omitempty"`
	Over   bool   `json:"over,omitempty"`
	Code   int    `json:"code,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Dir is where the script and the socket are: a short path without spaces, for the user alone.
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".shalom"), err
}

func socket(dir string) string { return filepath.Join(dir, "terminal.sock") }

// Open puts the scripts there and answers them: run does what is asked and says what comes of it, until it is over.
func Open(dir, program string, run func(a Ask, say func(Said) error)) (io.Closer, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	for name, does := range map[string]string{"terminal": "runs a command in a terminal inside the app", "pane": "writes on the pane of this session", "fork": "starts a forked session next to this one",
		"sessions": "lists the other sessions on this computer", "ask": "writes to another session and prints its answer"} {
		script := "#!/bin/sh\n# Ask Shalom: " + does + ".\nexec " + quote(program) + " " + name + " \"$@\"\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			return nil, err
		}
	}
	at := socket(dir)
	if c, err := net.DialTimeout("unix", at, time.Second); err == nil {
		_ = c.Close()
		return nil, errors.New("another Ask Shalom answers already")
	}
	_ = os.Remove(at) // of one that is gone
	l, err := net.Listen("unix", at)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(at, 0o600); err != nil {
		_ = l.Close()
		return nil, err
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				var a Ask
				_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
				if json.NewDecoder(io.LimitReader(c, 1<<20)).Decode(&a) != nil {
					return
				}
				out := json.NewEncoder(c)
				run(a, func(s Said) error { return out.Encode(s) })
			}()
		}
	}()
	return l, nil
}

// Call is the side of the terminal script: it has the app run args, writes what it says to out, and gives its exit code.
func Call(dir string, args []string, out, problems io.Writer) int {
	fail := func(why string) int {
		fmt.Fprintln(problems, "Ask Shalom:", why)
		return 125
	}
	if len(args) == 0 || strings.TrimSpace(strings.Join(args, "")) == "" {
		return fail("say which command, as one text: terminal 'ssh host uptime'")
	}
	command := args[0]
	if len(args) > 1 {
		for i := range args {
			args[i] = quote(args[i])
		}
		command = strings.Join(args, " ")
	}
	wd, _ := os.Getwd()
	c, err := net.DialTimeout("unix", socket(dir), 3*time.Second)
	if err != nil {
		return fail("the app isn't open, so there is no terminal. Ask the user to open it")
	}
	defer c.Close()
	if err := json.NewEncoder(c).Encode(Ask{Session: os.Getenv("ASK_SHALOM_SESSION"), Dir: wd, Command: command}); err != nil {
		return fail(err.Error())
	}
	in := json.NewDecoder(bufio.NewReader(c))
	p := plain{to: out}
	for {
		var s Said
		if err := in.Decode(&s); err != nil {
			p.end()
			return fail("the app was closed before the command was over")
		}
		p.write(s.Output)
		switch {
		case s.Error != "":
			p.end()
			return fail(s.Error)
		case s.Over:
			p.end()
			if s.Code < 0 {
				return fail("the user stopped it")
			}
			return s.Code
		}
	}
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

var escapes = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[()][0-9A-B]|[@-Z\\-_=>])|[\x00-\x07\x0b\x0c\x0e-\x1a\x1c-\x1f]`)

// plain writes a terminal's output line by line, without colors and with lines written over as they were last.
type plain struct {
	to   io.Writer
	rest string
}

func (p *plain) write(b []byte) {
	p.rest += string(b)
	i := strings.LastIndexByte(p.rest, '\n')
	if i < 0 {
		return
	}
	for _, l := range strings.Split(p.rest[:i], "\n") {
		p.line(l)
	}
	p.rest = p.rest[i+1:]
}

func (p *plain) line(l string) {
	l = strings.TrimRight(escapes.ReplaceAllString(l, ""), "\r")
	fmt.Fprintln(p.to, strings.ToValidUTF8(l[strings.LastIndexByte(l, '\r')+1:], ""))
}

func (p *plain) end() {
	if strings.TrimSpace(p.rest) != "" {
		p.line(p.rest)
	}
	p.rest = ""
}
