// Package service is the session service that runs inside every agent (session.Port on localhost):
// the program's sessions as tmux sessions, their state read from the screen by the program, and one
// pane per session pushed to Kevaso or served on /v1/panes for the Kubernetes sidecar.
package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/session"
)

// LoginAsk starts a needs-you ask that means the program must be signed in again.
const LoginAsk = "sign in:"

type Config struct {
	Spec    v1.AgentSpec
	Program program.Program
	Tmux    Tmux
	// OwnServer: start the tmux server here (Kevaso, local). False for the sidecar: the agent
	// container keeps the server.
	OwnServer bool
	Workdir   string
	Panes     PaneOutput
	// Poll is how often states are read and panes published.
	Poll time.Duration
}

type Service struct {
	cfg Config

	adding sync.Mutex // one workspace is added at a time

	mu       sync.Mutex
	track    map[string]*tracked
	models   modelCache
	settings *settingsGuard
	chats    map[string]*chatCache
	panes    []session.Pane
	stamps   map[string]string // of the pages on panes, by path
	stampT   time.Time
	login    string
	loginT   time.Time
	loginM   string // loginMark when the waiting sessions were last restarted
}

// tracked is what the service remembers of a session between screen reads: only enough to tell a
// finished turn from a fresh session. The session itself lives in tmux.
type tracked struct {
	busy    bool      // a turn was asked for (prompt, send, answer) and hasn't ended
	sawWork bool      // seen running since then
	busyAt  time.Time // when
	loading bool      // the program is only starting: it can sit idle a while before its first turn
	ended   bool      // a turn has ended since the last input
	remote  string    // remote-control note for the pane
}

func New(cfg Config) (*Service, error) {
	if cfg.Program == nil {
		return nil, errors.New("no program")
	}
	if err := cfg.Program.Validate(cfg.Spec.Program); err != nil {
		return nil, err
	}
	if cfg.Poll == 0 {
		cfg.Poll = time.Second
	}
	if cfg.Workdir == "" {
		home, _ := os.UserHomeDir()
		cfg.Workdir = home + "/work"
	}
	if cfg.Panes == nil {
		cfg.Panes = &Served{}
	}
	s := &Service{cfg: cfg, track: map[string]*tracked{}, chats: map[string]*chatCache{}, login: "unknown"}
	s.settings = &settingsGuard{file: cfg.Program.Settings(), copy: "ask-shalom", run: s.runThere}
	return s, nil
}

var nameRE = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$`)

var (
	ErrNotFound = errors.New("no such session")
	ErrExists   = errors.New("session exists")
	ErrBadName  = errors.New("session names are 1-48 letters, digits, - or _, starting with a letter or digit")
)

func (s *Service) ready(ctx context.Context) error {
	if s.cfg.OwnServer {
		if err := os.MkdirAll(s.cfg.Workdir, 0o755); err != nil {
			return err
		}
		return s.cfg.Tmux.EnsureServer(ctx)
	}
	if !s.cfg.Tmux.Running(ctx) {
		return errors.New("the agent's tmux server is not running (is the agent container's keeper up?)")
	}
	return nil
}

func (s *Service) Start(ctx context.Context, req session.StartRequest) (session.Session, error) {
	if !nameRE.MatchString(req.Name) {
		return session.Session{}, ErrBadName
	}
	if err := s.ready(ctx); err != nil {
		return session.Session{}, err
	}
	if _, err := s.Get(ctx, req.Name); err == nil {
		return session.Session{}, ErrExists
	}
	ws, err := s.workFolder(ctx, req.Workspace)
	if err != nil {
		return session.Session{}, err
	}
	spec, id, pick := s.cfg.Spec.Program, newID(), ""
	if req.Pick != nil && req.Pick.Model != "" {
		if err := checkPick(*req.Pick); err != nil {
			return session.Session{}, err
		}
		pick = pickText(*req.Pick)
		spec = picked(s.cfg.Program, spec, pick)
	}
	cmd := s.cfg.Program.SessionCommand(spec, req.Name, id, req.Prompt)
	var keys, remote string
	if s.cfg.Spec.RemoteControl {
		newCmd, k, err := s.cfg.Program.RemoteControl(spec, req.Name, cmd)
		if err != nil {
			remote = "remote control: " + err.Error()
		} else {
			if newCmd != nil {
				cmd = newCmd
			}
			keys, remote = k, "remote control on"
		}
		log.Printf("session %s: %s", req.Name, remote)
	}
	title := firstLine(req.Prompt)
	if title == "" {
		title = req.Name
	}
	if pick != "" {
		if err := s.settings.hold(ctx); err != nil {
			return session.Session{}, err
		}
		defer s.settings.releaseLater(ctx)
	}
	if err := s.cfg.Tmux.New(ctx, tmuxSession{Name: req.Name, ID: id, Title: title, Created: time.Now(), Pick: pick, Workspace: ws.Name, Dir: ws.Path}, ws.Path, withLogin(Quote(cmd))); err != nil {
		return session.Session{}, err
	}
	s.mu.Lock()
	s.track[req.Name] = &tracked{busy: req.Prompt != "", loading: true, busyAt: time.Now(), remote: remote}
	s.mu.Unlock()
	if keys != "" {
		go func() { // type the remote-control command once the program shows its prompt
			time.Sleep(3 * time.Second)
			_ = s.cfg.Tmux.SendText(context.Background(), req.Name, keys)
		}()
	}
	return s.Get(ctx, req.Name)
}

func (s *Service) List(ctx context.Context) ([]session.Session, error) {
	ts, err := s.cfg.Tmux.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]session.Session, 0, len(ts))
	for _, t := range ts {
		out = append(out, s.read(ctx, t))
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, name string) (session.Session, error) {
	ts, err := s.cfg.Tmux.List(ctx)
	if err != nil {
		return session.Session{}, err
	}
	for _, t := range ts {
		if t.Name == name {
			return s.read(ctx, t), nil
		}
	}
	return session.Session{}, ErrNotFound
}

// read works out one session's state: a dead pane is done or failed by exit status; otherwise the
// program reads the screen, and the service turns "idle after a turn" into done.
func (s *Service) read(ctx context.Context, t tmuxSession) session.Session {
	out := session.Session{Name: t.Name, Workspace: t.Workspace, Title: t.Title, Started: t.Created, Note: t.Note, Progress: t.Progress}
	if t.Page != "" {
		s.mu.Lock()
		out.Page = &session.Page{Path: t.Page, Version: s.stamps[t.Page]}
		s.mu.Unlock()
	}
	if t.Dead {
		if t.DeadStatus == 0 {
			out.State = string(v1.SessionDone)
		} else {
			out.State, out.Ask = string(v1.SessionFailed), fmt.Sprintf("the program exited with status %d", t.DeadStatus)
			if l := lastWords(ctx, s.cfg.Tmux, t.Name); l != "" {
				out.Ask += ": " + l
			}
		}
		return out
	}
	screen, err := s.cfg.Tmux.Capture(ctx, t.Name, 0)
	if err != nil {
		out.State, out.Ask = string(v1.SessionFailed), err.Error()
		return out
	}
	st, ask := s.cfg.Program.State(screen)
	used, most := s.cfg.Program.ContextUse(screen, "")
	out.Model = s.cfg.Program.ModelOn(screen, "")
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.chats[t.Name]; used == 0 && most == 0 && c != nil {
		used = int(c.used.Load())
	}
	if c := s.chats[t.Name]; c != nil && c.said.Load() > 0 {
		out.Active = time.UnixMilli(c.said.Load()).UTC()
	}
	if c := s.chats[t.Name]; out.Model == "" && c != nil {
		out.Model, _ = c.model.Load().(string)
	}
	if used > 0 || most > 0 {
		out.Context = &session.Context{Used: used, Max: most}
	}
	tr := s.track[t.Name]
	if tr == nil { // started before this service did: no history
		tr = &tracked{}
		s.track[t.Name] = tr
	}
	switch st {
	case v1.SessionRunning, v1.SessionNeedsYou:
		if st == v1.SessionRunning {
			tr.sawWork = true
		}
	case v1.SessionIdle, v1.SessionDone:
		// A turn that ended: seen working, or asked for more than 3 s ago (a short turn between
		// reads; 20 s when the program is starting). Until then the old screen (an earlier answer) doesn't count.
		grace := 3 * time.Second
		if tr.loading {
			grace = 20 * time.Second
		}
		if tr.busy && (tr.sawWork || time.Since(tr.busyAt) > grace) {
			tr.busy, tr.sawWork, tr.loading, tr.ended = false, false, false, true
			if c := s.chats[t.Name]; c != nil {
				c.ended.Store(true)
			}
		}
		if tr.busy {
			st = v1.SessionRunning
		} else if tr.ended {
			st = v1.SessionDone
		}
	case v1.SessionFailed:
		tr.busy, tr.sawWork, tr.ended = false, false, true
	}
	out.State, out.Ask = string(st), ask
	return out
}

func (s *Service) input(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tr := s.track[name]; tr != nil {
		tr.busy, tr.sawWork, tr.ended, tr.busyAt = true, false, false, time.Now()
	} else {
		s.track[name] = &tracked{busy: true, busyAt: time.Now()}
	}
}

// Send types text into a session. If its program has exited, the text starts it again, on with the same
// conversation: a session only ends when it is stopped.
func (s *Service) Send(ctx context.Context, name, text string) error {
	ts, err := s.cfg.Tmux.List(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(ts, func(t tmuxSession) bool { return t.Name == name })
	if i < 0 {
		return ErrNotFound
	}
	if t := ts[i]; t.ID != "" && (t.Dead || s.outdated(ctx, t, text)) {
		cmd := continueCommand(ctx, s.cfg.Program, picked(s.cfg.Program, s.cfg.Spec.Program, t.Pick), name, t.ID, text, t.Dir, s.runThere)
		if t.Pick != "" {
			if err := s.settings.hold(ctx); err != nil {
				return err
			}
			defer s.settings.releaseLater(ctx)
		}
		if err := s.cfg.Tmux.Respawn(ctx, name, cmd); err != nil {
			return err
		}
		s.input(name)
		s.mu.Lock()
		s.track[name].loading = true
		s.mu.Unlock()
		return nil
	}
	if err := s.cfg.Tmux.SendText(ctx, name, text); err != nil {
		return err
	}
	s.input(name)
	return nil
}

// outdated: the session's program was started with an older briefing, and can be started again with
// its conversation now. Not for a command: it may be about what the running program has open.
func (s *Service) outdated(ctx context.Context, t tmuxSession, text string) bool {
	if t.Told == program.BriefingID() || strings.HasPrefix(strings.TrimSpace(text), "/") {
		return false
	}
	if st := s.read(ctx, t).State; st != string(v1.SessionIdle) && st != string(v1.SessionDone) {
		return false
	}
	argv := inFolder(t.Dir, s.cfg.Program.Resumable(t.ID))
	if argv == nil {
		return false
	}
	rc, _, err := s.runThere(ctx, argv)
	return err == nil && rc == 0
}

func (s *Service) Answer(ctx context.Context, name string, approve bool) error {
	cur, err := s.Get(ctx, name)
	if err != nil {
		return err
	}
	if cur.State != string(v1.SessionNeedsYou) {
		return fmt.Errorf("session %s is %s, not waiting for an answer", name, cur.State)
	}
	screen, err := s.cfg.Tmux.Capture(ctx, name, 0)
	if err != nil {
		return err
	}
	keys, err := s.cfg.Program.Answer(screen, approve)
	if err != nil {
		return err
	}
	if err := s.cfg.Tmux.SendKeys(ctx, name, strings.Fields(keys)...); err != nil {
		return err
	}
	s.input(name)
	return nil
}

func (s *Service) Output(ctx context.Context, name string, lines int) (session.Output, error) {
	if _, err := s.Get(ctx, name); err != nil {
		return session.Output{}, err
	}
	if lines <= 0 {
		lines = 50
	}
	all, err := s.cfg.Tmux.Capture(ctx, name, lines)
	if err != nil {
		return session.Output{}, err
	}
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return session.Output{Lines: all}, nil
}

func (s *Service) Stop(ctx context.Context, name string) error {
	if _, err := s.Get(ctx, name); err != nil {
		return err
	}
	if err := s.cfg.Tmux.Kill(ctx, name); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.track, name)
	delete(s.chats, name)
	s.mu.Unlock()
	return nil
}

// Health checks the program's login at most once a minute, where the program runs. A sign-in ask
// on any session while the files say signed in means the login expired.
func (s *Service) Health(ctx context.Context) session.Health {
	h := session.Health{OK: s.cfg.Tmux.Running(ctx), Program: s.cfg.Program.Kind()}
	s.mu.Lock()
	every := time.Minute
	if s.login != "valid" || s.askingLogin() { // a login made in the app can land any moment
		every = 5 * time.Second
	}
	stale := time.Since(s.loginT) > every
	s.mu.Unlock()
	if stale && h.OK {
		state := "unknown"
		if rc, err := s.loginCheck(ctx); err == nil {
			state = map[bool]string{true: "valid", false: "missing"}[rc == 0]
		}
		mark := s.cfg.Tmux.Mark(ctx, loginMark)
		s.mu.Lock()
		arrived := state == "valid" && mark != "" && mark != s.loginM
		if arrived {
			s.loginM = mark
		}
		s.login, s.loginT = state, time.Now()
		s.mu.Unlock()
		if arrived {
			s.resumeSignedOut(ctx)
		}
	}
	s.mu.Lock()
	h.Login = s.login
	asking := s.askingLogin()
	s.mu.Unlock()
	if h.Login == "valid" && asking {
		h.Login = "expired"
	}
	return h
}

// askingLogin says whether a session is stopped at a sign-in screen. Call with s.mu held.
func (s *Service) askingLogin() bool {
	for _, p := range s.panes {
		if p.State == string(v1.SessionNeedsYou) && strings.HasPrefix(p.Message, LoginAsk) {
			return true
		}
	}
	return false
}

// resumeSignedOut restarts the sessions that stopped at a sign-in screen once the login is there: one
// with a conversation goes on with it; one without gets the command and first task it began with.
func (s *Service) resumeSignedOut(ctx context.Context) {
	ts, err := s.cfg.Tmux.List(ctx)
	if err != nil {
		return
	}
	for _, t := range ts {
		x := s.read(ctx, t)
		if x.State != string(v1.SessionNeedsYou) || !strings.HasPrefix(x.Ask, LoginAsk) {
			continue
		}
		if t.Pick != "" && s.settings.hold(ctx) == nil {
			s.settings.releaseLater(ctx)
		}
		if err := s.cfg.Tmux.Respawn(ctx, x.Name, s.signedInCommand(ctx, x.Name, t.ID, t.Pick, t.Dir)); err != nil {
			log.Printf("session %s: restart after sign-in: %v", x.Name, err)
			continue
		}
		s.input(x.Name)
		log.Printf("session %s: restarted after sign-in", x.Name)
	}
}

// signedInCommand goes on with a session's conversation; empty, for the command it began with, when it
// has none yet.
func (s *Service) signedInCommand(ctx context.Context, name, id, pick, dir string) string {
	argv := inFolder(dir, s.cfg.Program.Transcript(id))
	if id == "" || argv == nil {
		return ""
	}
	if rc, out, err := s.runThere(ctx, argv); err != nil || rc != 0 || len(s.cfg.Program.ParseTranscript(out)) == 0 {
		return ""
	}
	return withLogin(Quote(s.cfg.Program.ResumeCommand(picked(s.cfg.Program, s.cfg.Spec.Program, pick), name, id, "")))
}

// loginCheck runs the program's login check where the program runs: right here when this service
// owns the tmux server (Kevaso, local), else in the agent container through tmux (sidecar). tmux
// 3.4 (Ubuntu 24.04) doesn't print run-shell output to the client, so only the sidecar uses it.
func (s *Service) loginCheck(ctx context.Context) (int, error) {
	argv := s.cfg.Program.LoginCheck()
	if !s.cfg.OwnServer {
		rc, _, err := s.cfg.Tmux.Shell(ctx, argv)
		return rc, err
	}
	err := exec.CommandContext(ctx, argv[0], argv[1:]...).Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return 0, nil
	case errors.As(err, &ee):
		return ee.ExitCode(), nil
	}
	return -1, err
}

// Panes is one pane per session, as last published.
func (s *Service) Panes() []session.Pane {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]session.Pane{}, s.panes...)
}

// Run reads every session's state each Poll and publishes the panes until ctx ends.
func (s *Service) Run(ctx context.Context) {
	if s.cfg.OwnServer {
		if err := s.ready(ctx); err != nil {
			log.Printf("tmux: %v", err)
		}
	}
	tick := time.NewTicker(s.cfg.Poll)
	defer tick.Stop()
	for {
		ss, err := s.List(ctx)
		if err != nil {
			log.Printf("list: %v", err)
		} else {
			s.stampPages(ctx, ss)
			panes := make([]session.Pane, 0, len(ss))
			for _, x := range ss {
				p := session.Pane{Name: x.Name, State: x.State, Title: x.Title, Message: x.Ask, Progress: x.Progress}
				if p.Message == "" {
					p.Message = x.Note
				}
				s.mu.Lock()
				if tr := s.track[x.Name]; tr != nil && tr.remote != "" && p.Message == "" {
					p.Message = tr.remote
				}
				s.mu.Unlock()
				panes = append(panes, p)
			}
			s.mu.Lock()
			s.panes = panes
			s.mu.Unlock()
			if err := s.cfg.Panes.Publish(ctx, panes); err != nil {
				log.Printf("panes: %v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// stampPages notes when the pages on the panes last changed, so the app knows to read them again.
func (s *Service) stampPages(ctx context.Context, ss []session.Session) {
	var argv []string
	for _, x := range ss {
		if x.Page != nil && !slices.Contains(argv, x.Page.Path) {
			argv = append(argv, x.Page.Path)
		}
	}
	if len(argv) == 0 || time.Since(s.stampT) < 2*time.Second {
		return
	}
	s.stampT = time.Now()
	// One line a path, in order: size and time, or nothing after the @ for a file that isn't there.
	_, out, err := s.runThere(ctx, append([]string{"sh", "-c", `for f; do echo "@$(ls -lL --full-time -- "$f" 2>/dev/null)"; done`, "sh"}, argv...))
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if err != nil || len(lines) != len(argv) {
		return
	}
	now := map[string]string{}
	for i, p := range argv {
		if l := strings.TrimPrefix(lines[i], "@"); l != "" {
			sum := sha256.Sum256([]byte(l))
			now[p] = hex.EncodeToString(sum[:6])
		}
	}
	s.mu.Lock()
	s.stamps = now
	s.mu.Unlock()
}

// lastWords is the last line the program printed before its pane died.
func lastWords(ctx context.Context, tm Tmux, name string) string {
	lines, err := tm.Capture(ctx, name, 50)
	if err != nil {
		return ""
	}
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l != "" && !strings.HasPrefix(l, "Pane is dead") {
			return firstLine(l)
		}
	}
	return ""
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > 60 {
		s = string(r[:59]) + "…"
	}
	return s
}
