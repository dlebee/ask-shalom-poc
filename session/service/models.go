package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/session"
)

// modelCache: listing models starts the program and asks its server, so once in a while is enough.
type modelCache struct {
	mu   sync.Mutex
	at   time.Time
	list []session.Model
}

func (s *Service) Models(ctx context.Context) ([]session.Model, error) {
	c := &s.models
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.list) > 0 && time.Since(c.at) < 10*time.Minute {
		return c.list, nil
	}
	out := ""
	if argv := s.cfg.Program.Models(); argv != nil {
		rc, o, err := s.runThere(ctx, argv)
		if err != nil {
			return nil, err
		}
		if rc != 0 {
			return nil, fmt.Errorf("listing models: exit %d", rc)
		}
		out = o
	}
	ms := s.cfg.Program.ParseModels(out)
	if len(ms) == 0 {
		return []session.Model{}, nil // not signed in yet, say: ask again next time
	}
	c.list, c.at = ms, time.Now()
	return ms, nil
}

var pickRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]*$`)

// checkPick: these words are typed into a program and put on its command line.
func checkPick(p session.ModelPick) error {
	for _, w := range []string{p.Model, p.Window, p.Effort} {
		if w != "" && !pickRE.MatchString(w) {
			return fmt.Errorf("bad model choice %q", w)
		}
	}
	return nil
}

func pickText(p session.ModelPick) string {
	b, _ := json.Marshal(p)
	return string(b)
}

// picked is the program's options with a session's own model in them, if it has one.
func picked(prog program.Program, spec v1.ProgramSpec, pick string) v1.ProgramSpec {
	var p session.ModelPick
	if pick == "" || json.Unmarshal([]byte(pick), &p) != nil || p.Model == "" || checkPick(p) != nil {
		return spec
	}
	return prog.Use(spec, p)
}

// SetModel goes on with a session's conversation on another model. It is this session's only: the
// program also saves the choice for new ones, and that is undone.
func (s *Service) SetModel(ctx context.Context, name string, pick session.ModelPick) error {
	if err := checkPick(pick); err != nil {
		return err
	}
	if pick.Model == "" {
		return errors.New("which model?")
	}
	ts, err := s.cfg.Tmux.List(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(ts, func(t tmuxSession) bool { return t.Name == name })
	if i < 0 {
		return ErrNotFound
	}
	if ts[i].Dead { // it starts with the new model at the next message
		return s.cfg.Tmux.SetPick(ctx, name, pickText(pick))
	}
	if ts[i].Pick == pickText(pick) {
		return nil
	}
	switch cur := s.read(ctx, ts[i]); cur.State {
	case string(v1.SessionRunning):
		return errors.New("it is working; change the model when it has answered")
	case string(v1.SessionNeedsYou):
		return errors.New("it is waiting for your answer first")
	}
	before, err := s.cfg.Tmux.Capture(ctx, name, 0)
	if err != nil {
		return err
	}
	if err := s.settings.hold(ctx); err != nil {
		return err
	}
	defer func() {
		time.Sleep(300 * time.Millisecond) // it saves a moment after it says so
		s.settings.release(ctx)
	}()
	for _, line := range s.cfg.Program.Switch(pick) {
		if err := s.cfg.Tmux.SendText(ctx, name, line); err != nil {
			return err
		}
		if err := s.switched(ctx, name, line, before, pick); err != nil {
			return err
		}
		if before, err = s.cfg.Tmux.Capture(ctx, name, 0); err != nil {
			return err
		}
	}
	return s.cfg.Tmux.SetPick(ctx, name, pickText(pick))
}

// switched waits for the program's answer. The one from the last time can still be on the screen: the
// same words again only count once there has been time for others.
func (s *Service) switched(ctx context.Context, name, line string, before []string, pick session.ModelPick) error {
	old, _ := s.cfg.Program.Switched(before)
	said, done := "", false
	for n := range 40 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
		now, err := s.cfg.Tmux.Capture(ctx, name, 0)
		if err != nil {
			return err
		}
		if typing(now) {
			// Its list of suggestions takes an Enter for itself, once for each part of the command.
			if n%3 == 2 && n < 20 {
				if err := s.cfg.Tmux.SendKeys(ctx, name, "Enter"); err != nil {
					return err
				}
			}
			continue
		}
		if said, done = s.cfg.Program.Switched(now); said != "" && said != old {
			break
		}
		if n >= 10 {
			if said, done = s.cfg.Program.Switched(answerTo(line, now)); said != "" {
				break
			}
		}
		if n >= 10 && s.uses(now, pick) { // it says nothing when it already had it
			return nil
		}
	}
	switch {
	case done:
		return nil
	case said != "":
		return errors.New("it didn't change: " + said)
	}
	if now, err := s.cfg.Tmux.Capture(ctx, name, 0); err == nil && typing(now) {
		_ = s.cfg.Tmux.SendKeys(ctx, name, "C-u") // not left there for the next message to be added to
	}
	return errors.New("the program didn't say whether it changed the model; look at its terminal")
}

// uses: the screen shows the program on that model already.
func (s *Service) uses(screen []string, p session.ModelPick) bool {
	name := p.Model
	s.models.mu.Lock()
	for _, m := range s.models.list {
		if m.ID == p.Model {
			name = m.Name
		}
	}
	s.models.mu.Unlock()
	on, effort, _ := strings.Cut(s.cfg.Program.ModelOn(screen, ""), " (")
	if on != name || p.Effort != "" && strings.TrimSuffix(effort, ")") != p.Effort {
		return false
	}
	_, most := s.cfg.Program.ContextUse(screen, "")
	return p.Window == "" || most == sizeOf(p.Window)
}

// sizeOf reads 256k and 1m.
func sizeOf(s string) int {
	unit := 1000
	if strings.HasSuffix(s, "m") {
		unit = 1000000
	}
	n, _ := strconv.Atoi(strings.TrimRight(s, "km"))
	return n * unit
}

// prompted is a line with a prompt sign: the message box, or something said earlier. In a box with
// borders the sign comes after one.
var prompted = regexp.MustCompile(`^[\s│┃]*[❯>](?:\s+(.*?))?[\s│┃]*$`)

// typing: the command is still in the message box, which is the last prompt on the screen. The ones
// above it are what was said before, and stay there.
func typing(screen []string) bool {
	for i := len(screen) - 1; i >= 0; i-- {
		if m := prompted.FindStringSubmatch(screen[i]); m != nil {
			return strings.HasPrefix(m[1], "/model") || strings.HasPrefix(m[1], "/effort")
		}
	}
	return false
}

// answerTo is what the screen shows after the last time line was said.
func answerTo(line string, screen []string) []string {
	for i := len(screen) - 1; i >= 0; i-- {
		if m := prompted.FindStringSubmatch(screen[i]); m != nil && strings.TrimSpace(m[1]) == line {
			return screen[i+1:]
		}
	}
	return nil
}
