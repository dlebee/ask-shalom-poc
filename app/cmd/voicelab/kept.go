package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom/cli"
)

// kept is one conversation with a Claude model, whose CLI stays open between sentences. Started anew for
// each it takes about 4 s; kept open, about 2.
type kept struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	dir   string
	lines chan claudeLine
	one   chan struct{} // held while it is answering
}

type claudeLine struct {
	Type    string
	Result  string
	IsError bool `json:"is_error"`
}

const asJSON = "\nAnswer with exactly one JSON object and nothing else: " +
	`{"meant": "<the words they really said>", "sure": true or false, "answer": "<one or two short sentences, to be spoken>"}`

func keepClaude(model, system string) (*kept, error) {
	bin, err := cli.Find("claude")
	if err != nil {
		return nil, errors.New("Claude Code isn't installed on this Mac")
	}
	dir, err := os.MkdirTemp("", "voicelab-claude-") // an empty folder, so it sees no project
	if err != nil {
		return nil, err
	}
	k := &kept{dir: dir, lines: make(chan claudeLine, 64), one: make(chan struct{}, 1)}
	k.cmd = exec.Command(bin, "-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--tools", "", "--strict-mcp-config",
		"--no-session-persistence", "--disable-slash-commands", "--system-prompt", system, "--model", model)
	k.cmd.Dir, k.cmd.WaitDelay = dir, time.Second
	if k.in, err = k.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := k.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := k.cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		defer close(k.lines)
		s := bufio.NewScanner(out)
		s.Buffer(nil, 16<<20)
		for s.Scan() {
			var l claudeLine
			if json.Unmarshal(s.Bytes(), &l) == nil && l.Type == "result" {
				k.lines <- l
			}
		}
	}()
	return k, nil
}

func (k *kept) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = k.in.Write(append(b, '\n'))
	return err
}

// ask says text and returns the answer. When ctx ends first, it is told to stop and that answer is dropped.
func (k *kept) ask(ctx context.Context, text string) (string, error) {
	select {
	case k.one <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	free := func() { <-k.one }
	if err := k.write(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}}); err != nil {
		free()
		return "", errors.New("Claude stopped; end this conversation and start again")
	}
	select {
	case l, ok := <-k.lines:
		free()
		switch {
		case !ok:
			return "", errors.New("Claude stopped; end this conversation and start again")
		case l.IsError:
			return "", fmt.Errorf("Claude: %s", l.Result)
		}
		return l.Result, nil
	case <-ctx.Done():
		_ = k.write(map[string]any{"type": "control_request", "request_id": fmt.Sprint(time.Now().UnixNano()), "request": map[string]any{"subtype": "interrupt"}})
		go func() { // the next question waits for this one's end
			defer free()
			select {
			case <-k.lines:
			case <-time.After(30 * time.Second):
				_ = k.cmd.Process.Kill()
			}
		}()
		return "", ctx.Err()
	}
}

func (k *kept) close() {
	_ = k.in.Close()
	_ = k.cmd.Process.Kill()
	_ = k.cmd.Wait()
	_ = os.RemoveAll(k.dir)
}

// readMeaning takes the JSON object out of an answer.
func readMeaning(s, heard string) meaning {
	var v struct {
		Meant, Answer string
		Sure          *bool
	}
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i < 0 || j < i || json.Unmarshal([]byte(s[i:j+1]), &v) != nil {
		return meaning{Meant: heard, Answer: strings.TrimSpace(s), Sure: true}
	}
	if strings.TrimSpace(v.Meant) == "" {
		v.Meant = heard
	}
	return meaning{Meant: v.Meant, Answer: v.Answer, Sure: v.Sure == nil || *v.Sure}
}
