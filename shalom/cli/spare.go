package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

// spare is a Claude CLI already started and waiting for its one question, which saves the second it takes
// to start. Each step gets a new one: every question carries the whole conversation, so one that went on
// would read it over and over. A waiting one has asked its model nothing, and costs nothing.
type spare struct {
	bin, model, dir string

	mu     sync.Mutex
	next   *waiting
	closed bool
}

type waiting struct {
	system string // a CLI is started with its instructions, so it only fits questions with the same
	cmd    *exec.Cmd
	in     io.WriteCloser
	result chan claudeResult // closed when the program has ended
	gone   chan struct{}
	renew  *time.Timer
}

// spareFor is how long one waits before a newer one takes its place, so that its sign-in stays fresh.
var spareFor = 30 * time.Minute

func (s *spare) start(system string) (*waiting, error) {
	cmd := exec.Command(s.bin, append(claudeArgs(s.model, system, "stream-json"), "--input-format", "stream-json", "--verbose")...)
	cmd.Dir, cmd.WaitDelay = s.dir, time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	w := &waiting{system: system, cmd: cmd, in: in, result: make(chan claudeResult, 1), gone: make(chan struct{})}
	go func() {
		l := bufio.NewScanner(out)
		l.Buffer(nil, 16<<20)
		for l.Scan() {
			var r struct {
				Type string `json:"type"`
				claudeResult
			}
			if json.Unmarshal(l.Bytes(), &r) == nil && r.Type == "result" {
				select {
				case w.result <- r.claudeResult:
				default:
				}
			}
		}
		close(w.gone)
		close(w.result)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	return w, nil
}

func (w *waiting) stop() {
	if w.renew != nil {
		w.renew.Stop()
	}
	_ = w.in.Close()
	_ = w.cmd.Process.Kill()
}

// ahead has one waiting for system.
func (s *spare) ahead(system string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if w := s.next; w != nil {
		select {
		case <-w.gone:
		default:
			if w.system == system {
				return
			}
		}
		w.stop()
		s.next = nil
	}
	w, err := s.start(system)
	if err != nil {
		return // the step itself will say what is wrong
	}
	w.renew = time.AfterFunc(spareFor, func() {
		s.mu.Lock()
		mine := s.next == w
		if mine {
			s.next = nil
		}
		s.mu.Unlock()
		if mine {
			w.stop()
			s.ahead(system)
		}
	})
	s.next = w
}

// take gives the one that waits, or starts one now.
func (s *spare) take(system string) (*waiting, error) {
	s.mu.Lock()
	w := s.next
	s.next = nil
	s.mu.Unlock()
	if w != nil {
		w.renew.Stop()
		select {
		case <-w.gone:
		default:
			if w.system == system {
				return w, nil
			}
		}
		w.stop()
	}
	return s.start(system)
}

func (s *spare) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.next != nil {
		s.next.stop()
		s.next = nil
	}
}

func (s *spare) ask(ctx context.Context, system, prompt string, look []shalom.Picture) (shalom.Message, error) {
	w, err := s.take(system)
	if err != nil {
		return shalom.Message{}, err
	}
	defer w.stop()
	go s.ahead(system)
	var content any = prompt
	if len(look) > 0 { // the conversation names them in the same order
		var parts []any
		for _, p := range look {
			parts = append(parts, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": p.Mime, "data": p.Data}})
		}
		content = append(parts, map[string]any{"type": "text", "text": prompt})
	}
	b, err := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}})
	if err != nil {
		return shalom.Message{}, err
	}
	if _, err := w.in.Write(append(b, '\n')); err != nil {
		return shalom.Message{}, err
	}
	select {
	case r, ok := <-w.result:
		if !ok {
			return shalom.Message{}, errors.New("the Claude CLI stopped")
		}
		return r.message(s.bin)
	case <-ctx.Done():
		return shalom.Message{}, ctx.Err()
	}
}
