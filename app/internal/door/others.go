package door

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"
)

// Other is a message for another session of this computer. Without a name it asks which ones there are.
type Other struct {
	Name string `json:"name,omitempty"`
	Text string `json:"text,omitempty"`
}

// Others is the side of the sessions script: it lists them.
func Others(dir string, out, problems io.Writer) int {
	return other(dir, Other{}, out, problems)
}

// AskOther is the side of the ask script: it writes to one, waits, and prints its answer.
func AskOther(dir string, args []string, in io.Reader, out, problems io.Writer) int {
	if len(args) == 2 && args[1] == "-" { // a long one
		b, err := io.ReadAll(io.LimitReader(in, 200<<10))
		if err != nil {
			fmt.Fprintln(problems, "Ask Shalom:", err)
			return 1
		}
		args[1] = string(b)
	}
	if len(args) != 2 || strings.TrimSpace(args[0]) == "" || strings.TrimSpace(args[1]) == "" {
		fmt.Fprintln(problems, `usage: ask 'Name of the session' 'The message' (or - to read it from stdin). The command sessions lists the names`)
		return 2
	}
	return other(dir, Other{Name: args[0], Text: args[1]}, out, problems)
}

func other(dir string, o Other, out, problems io.Writer) int {
	c, err := net.DialTimeout("unix", socket(dir), 3*time.Second)
	if err != nil {
		fmt.Fprintln(problems, "Ask Shalom: the app isn't open, so other sessions can't be reached")
		return 1
	}
	defer c.Close()
	err = json.NewEncoder(c).Encode(Ask{Session: os.Getenv("ASK_SHALOM_SESSION"), ID: os.Getenv("CLAUDE_CODE_SESSION_ID"), Other: &o})
	for read := json.NewDecoder(bufio.NewReader(c)); err == nil; {
		var s Said
		if err = read.Decode(&s); err != nil {
			err = errors.New("the app was closed meanwhile. A message that was sent stays sent; its answer is in that session")
			break
		}
		if s.Error != "" {
			err = errors.New(s.Error)
			break
		}
		if len(s.Output) > 0 {
			fmt.Fprintln(out, string(s.Output))
		}
		if s.Over {
			return 0
		}
	}
	fmt.Fprintln(problems, "Ask Shalom:", err)
	return 1
}
