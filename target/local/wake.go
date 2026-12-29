package local

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom/cli"
)

// A session nobody has open is continued by Ask Shalom itself: Claude Code goes on with the same conversation
// for one message (claude -p --resume), so Claude Desktop doesn't have to be there. One that is open somewhere
// is left alone, because two of them would write to the same conversation.

// turn is one message being answered that way, or the last one that was.
type turn struct {
	over  time.Time // zero while it is at work
	why   string    // what went wrong
	asked int       // steps that wanted an approval, which nobody can give here, so they weren't done
}

func (t *turn) atWork() bool { return t != nil && t.over.IsZero() }

// job is what Claude Code is started with.
type job struct{ id, dir, model, effort, text string }

func (c *claude) wake(r row, text string) error {
	if st, err := os.Stat(r.cwd); err != nil || !st.IsDir() {
		return fmt.Errorf("not sent: the folder %s works in is gone", r.Name)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.turns[r.id].atWork() {
		return fmt.Errorf("not sent: %s is still working on your last message", r.Name)
	}
	wait, err := c.start(job{id: r.id, dir: r.cwd, model: r.model, effort: r.effort, text: text})
	if err != nil {
		return fmt.Errorf("not sent to %s: %w", r.Name, err)
	}
	t := &turn{}
	c.turns[r.id], c.at = t, time.Time{}
	go func() {
		asked, err := wait()
		c.mu.Lock()
		defer c.mu.Unlock()
		t.over, t.asked, c.at = c.now(), asked, time.Time{}
		if err != nil {
			t.why = err.Error()
		}
	}()
	return nil
}

// startClaude runs it in a session of its own, so it finishes its work also when the app is closed. It may do
// what the owner's settings allow without asking, and no more.
func startClaude(j job) (wait func() (int, error), err error) {
	bin, err := cli.Find("claude")
	if err != nil {
		return nil, errors.New("Claude Code isn't installed on this computer")
	}
	args := []string{"-p", "--resume", j.id, "--output-format", "json", "--permission-mode", "default"}
	if j.model != "" {
		args = append(args, "--model", j.model)
	}
	if j.effort != "" {
		args = append(args, "--effort", j.effort)
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir, cmd.Stdin, cmd.SysProcAttr = j.dir, strings.NewReader(j.text), &syscall.SysProcAttr{Setsid: true}
	for _, e := range os.Environ() { // the app may itself have been started from a Claude session
		if !strings.HasPrefix(e, "CLAUDE") || strings.HasPrefix(e, "CLAUDE_CONFIG_DIR=") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return func() (int, error) {
		err := cmd.Wait()
		return outcome(out.Bytes(), errs.String(), err)
	}, nil
}

// outcome reads what claude -p says at the end. The answer itself is read from the conversation.
func outcome(out []byte, errs string, err error) (asked int, _ error) {
	var r struct {
		Type    string            `json:"type"`
		Error   bool              `json:"is_error"`
		Result  string            `json:"result"`
		Denials []json.RawMessage `json:"permission_denials"`
	}
	if json.Unmarshal(out, &r) != nil { // or all its events, the result last
		var all []json.RawMessage
		if json.Unmarshal(out, &all) == nil && len(all) > 0 {
			_ = json.Unmarshal(all[len(all)-1], &r)
		}
	}
	if err == nil && !r.Error {
		return len(r.Denials), nil
	}
	for _, why := range []string{r.Result, errs} {
		if why, _, _ = strings.Cut(strings.TrimSpace(why), "\n"); why != "" {
			return len(r.Denials), errors.New(why)
		}
	}
	if err == nil {
		err = errors.New("Claude Code stopped with an error")
	}
	return len(r.Denials), err
}
