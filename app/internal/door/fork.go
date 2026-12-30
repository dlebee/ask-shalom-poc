package door

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"
)

// Fork is a session to start with the conversation of the one that asks.
type Fork struct {
	Name string `json:"name"`
	Task string `json:"task"`
}

// StartFork is the side of the fork script: it says what came of it, and gives the exit code.
func StartFork(dir string, args []string, in io.Reader, out, problems io.Writer) int {
	fail := func(why any) int {
		fmt.Fprintln(problems, "Ask Shalom:", why)
		return 1
	}
	if len(args) == 2 && args[1] == "-" { // a long one
		b, err := io.ReadAll(io.LimitReader(in, 200<<10))
		if err != nil {
			return fail(err)
		}
		args[1] = string(b)
	}
	if len(args) != 2 || strings.TrimSpace(args[0]) == "" || strings.TrimSpace(args[1]) == "" {
		return fail(`usage: fork 'Short name' 'The task' (or - to read the task from stdin)`)
	}
	c, err := net.DialTimeout("unix", socket(dir), 3*time.Second)
	if err != nil {
		return fail("the app isn't open, so no fork was started")
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(40 * time.Second))
	var s Said
	err = json.NewEncoder(c).Encode(Ask{Session: os.Getenv("ASK_SHALOM_SESSION"), ID: os.Getenv("CLAUDE_CODE_SESSION_ID"), Fork: &Fork{Name: args[0], Task: args[1]}})
	if err == nil {
		err = json.NewDecoder(c).Decode(&s)
	}
	if err == nil && s.Error != "" {
		err = errors.New(s.Error)
	}
	if err != nil {
		return fail(err)
	}
	fmt.Fprintf(out, "The forked session “%s” is at work. You get its report as a message.\n", s.Output)
	return 0
}
