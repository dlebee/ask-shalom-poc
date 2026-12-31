// Package backend is the Go side of the desktop app: the one service the UI calls. It talks only
// to the repo's interfaces (target, shalom), wired by a Wiring that is either fake or real.
package backend

import (
	"context"
	"errors"
	"fmt"
	"github.com/dlebee/ask-shalom-poc/shalom/router"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/app/internal/browser"
	"github.com/dlebee/ask-shalom-poc/app/internal/runs"
	"github.com/dlebee/ask-shalom-poc/app/internal/simulator"
	"github.com/dlebee/ask-shalom-poc/app/internal/vault"
	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/target"
	"github.com/dlebee/ask-shalom-poc/target/local"
	"github.com/dlebee/ask-shalom-poc/target/local/claude"
)

// Events the UI listens to.
const (
	EventAgents     = "agents"     // []AgentView, on every refresh
	EventChat       = "chat"       // ChatEntry, when Shalom says something on its own
	EventCurrent    = "current"    // PaneRef, the session Shalom takes "it" for
	EventRenamed    = "renamed"    // Renamed
	EventOpen       = "open"       // PaneRef, a session the user asked Shalom to open
	EventScreen     = "screen"     // string: one of tools.ScreenActions, asked of Shalom
	EventSettings   = "settings"   // Settings, changed by asking Shalom
	EventFocus      = "focus"      // PaneRef, the live pane changed session
	EventTranscript = "transcript" // Transcript
	EventSignIn     = "sign-in"    // SignInState
	EventVoiceLoad  = "voiceLoad"  // VoiceLoad, while an extra downloads
	EventVoiceLearn = "voiceLearn" // float64, how much of your voice it has heard, 0 to 1
	EventFile       = "file"       // FileAt, when Shalom shows a file
	EventThinking   = "thinking"   // bool: Shalom is working on an answer
	EventContext    = "context"    // session.Context, of Shalom's own model
	EventVoice      = "voice"      // VoiceState
	EventVoiceSetup = "voiceSetup" // VoiceSetup, while its model downloads
	EventDropped    = "dropped"    // Drop, a picture another program gave
	EventTerminals  = "terminals"  // []Terminal, that sessions opened in the app
	EventBrowser    = "browser"    // browser.State, when a page of the browser changes
	EventStats      = "stats"      // StatsProgress, while the statistics are read and when that is done
	EventSpeaking   = "speaking"   // string: the key given to ReadAloud, "" when it is quiet
)

func init() {
	application.RegisterEvent[[]AgentView](EventAgents)
	application.RegisterEvent[ChatEntry](EventChat)
	application.RegisterEvent[PaneRef](EventFocus)
	application.RegisterEvent[StatsProgress](EventStats)
	application.RegisterEvent[PaneRef](EventCurrent)
	application.RegisterEvent[Renamed](EventRenamed)
	application.RegisterEvent[PaneRef](EventOpen)
	application.RegisterEvent[string](EventScreen)
	application.RegisterEvent[Settings](EventSettings)
	application.RegisterEvent[Transcript](EventTranscript)
	application.RegisterEvent[SignInState](EventSignIn)
	application.RegisterEvent[session.Context](EventContext)
	application.RegisterEvent[bool](EventThinking)
	application.RegisterEvent[FileAt](EventFile)
	application.RegisterEvent[VoiceLoad](EventVoiceLoad)
	application.RegisterEvent[float64](EventVoiceLearn)
	application.RegisterEvent[VoiceState](EventVoice)
	application.RegisterEvent[VoiceSetup](EventVoiceSetup)
	application.RegisterEvent[string](EventSpeaking)
	application.RegisterEvent[Drop](EventDropped)
	application.RegisterEvent[[]Terminal](EventTerminals)
	application.RegisterEvent[browser.State](EventBrowser)
}

type Backend struct {
	w  Wiring
	st *store
	fl *fleet

	mu        sync.Mutex
	suggested suggested // the last, for when it is asked again
	chat      []ChatEntry
	seq       int
	focus     *PaneRef
	last      map[string]string    // agent/session -> state, for "it's done" notices
	since     map[string]time.Time // the same -> when it began on what it is working on
	given     map[string]bool      // the same -> it was given that here, not by the owner in the program itself
	quiet     map[string]time.Time // the same, on a computer -> when it finished what wasn't given here
	waiters   map[string]int       // the same -> calls waiting to say its answer
	said      map[string]time.Time // the same -> when a call last had its answer to say
	dictated  heardWords           // what click to talk heard last
	loud      sync.Mutex           // one answer is read aloud at a time
	voice     *voiceRun            // nil: not listening
	speak     context.CancelFunc   // stops what is being read aloud
	speakN    int
	emit      func(name string, data any)
	cancel    context.CancelFunc
	tokens    int                  // Shalom's model had this many in its context last time
	learning  context.CancelFunc   // of LearnVoice
	starting  map[string]time.Time // agents that are starting -> when they were first seen ready
	signIn    context.CancelFunc   // the sign-in under way (signin.go)

	asks   int                        // turns so far
	asking map[int]context.CancelFunc // the turns Shalom is thinking about

	model   shalom.Model // Shalom's own (models.go)
	release func()

	rt     *router.Router // Shalom over the current targets (assistant.go)
	rtKey  string
	shown  *PaneRef // set by show_pane during a turn
	asked  string   // the user's words of this turn
	taking bool     // Claude is asking the user whether sessions may be taken over

	judging  atomic.Bool        // waits.go
	round    time.Time          // when it last began, while judging is held
	verdicts map[string]verdict // the same -> what its last answer was found to wait for
	reminded reminder
	follows  follows // progress.go
	plans    plans   // usage.go
	stats    statistics
	calls    calls
	ctx      context.Context // until the app stops
	drops    drops           // drops.go

	runs      runs.All // what Run was pressed on, and what sessions had run
	terminals []Terminal
	door      io.Closer
	browser   *browser.Browser
	devices   *simulator.All
}

func New(w Wiring, settingsPath string) (*Backend, error) {
	st, err := openStore(settingsPath)
	if err != nil {
		return nil, err
	}
	b := &Backend{w: w, st: st, model: w.Model, release: func() {}, fl: newFleet(w.Open), last: map[string]string{}, since: map[string]time.Time{}, given: map[string]bool{}, quiet: map[string]time.Time{}, waiters: map[string]int{}, said: map[string]time.Time{}, starting: map[string]time.Time{}, emit: func(string, any) {}}
	b.calls.path, b.calls.list = w.CallsFile, w.Calls
	b.browser = browser.New(w.Window, application.InvokeSync, func(s browser.State) { b.emit(EventBrowser, s) })
	b.devices = simulator.New(simulator.Found)
	b.firstModel()
	b.readVerdicts()
	if st.get().SeenFrom == 0 {
		if _, err := st.update(func(s *Settings) { s.SeenFrom = time.Now().UnixMilli() }); err != nil {
			return nil, err
		}
	}
	return b, nil
}

func (b *Backend) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	if b.w.Door != "" {
		b.openDoor(b.w.Door)
	}
	if app := application.Get(); app != nil {
		b.emit = func(name string, data any) { app.Event.Emit(name, data) }
	}
	ctx, b.cancel = context.WithCancel(ctx)
	b.ctx = ctx
	b.tuneVoice()
	go b.watch(ctx)
	go b.keepStats(ctx)
	b.router() // has its model started, for a quick first answer
	if w, ok := b.w.Voice.(interface{ Warm() }); ok {
		go func() { // once the window is up
			time.Sleep(2 * time.Second)
			w.Warm()
		}()
	}
	return nil
}

func (b *Backend) ServiceShutdown() error {
	b.mu.Lock()
	if b.door != nil {
		_ = b.door.Close()
	}
	b.mu.Unlock()
	b.runs.Close()
	b.devices.Close()
	if b.cancel != nil {
		b.cancel()
	}
	b.StopVoice()
	b.StopSpeaking()
	if c, ok := b.w.Voice.(io.Closer); ok {
		return c.Close()
	}
	return nil
}

// ---- app state ----

type AppInfo struct {
	Mode       string     `json:"mode"` // fake, demo, real
	ModelName  string     `json:"modelName"`
	FirstRun   bool       `json:"firstRun"`
	Settings   Settings   `json:"settings"`
	VoiceState VoiceState `json:"voiceState"`
}

func (b *Backend) Info() AppInfo {
	s := b.st.get()
	b.mu.Lock()
	vs := b.voiceState()
	b.mu.Unlock()
	return AppInfo{Mode: b.w.Mode, ModelName: b.shalom().Name(), FirstRun: len(s.Targets) == 0, Settings: s, VoiceState: vs}
}

func (b *Backend) SetTheme(theme string) (Settings, error) {
	switch theme {
	case "system", "light", "dark":
	default:
		return b.st.get(), fmt.Errorf("unknown theme %q", theme)
	}
	return b.st.update(func(s *Settings) { s.Theme = theme })
}

func (b *Backend) SetVoice(v VoiceSettings) (Settings, error) {
	return b.voiceSetting(func(s *VoiceSettings) { *s = v })
}

func (b *Backend) Programs() []ProgramChoice { return b.w.Programs() }

// ---- targets ----

type TargetView struct {
	Ref     target.Ref    `json:"ref"`
	Health  target.Health `json:"health"`
	Checked string        `json:"checked"`
	Agents  int           `json:"agents"`
	// Size is what an agent that asks for nothing gets; an empty field is no limit.
	Size  v1.Size `json:"size"`
	Error string  `json:"error,omitempty"`
	// Vault is the closed vault its access is kept in, when that is why it can't be reached.
	Vault string `json:"vault,omitempty"`
}

// Vault is credential-vault as the Integrations page shows it.
func (b *Backend) Vault() vault.State {
	if b.w.Vault == nil {
		return vault.State{Vaults: []vault.Vault{}}
	}
	return b.w.Vault.State(context.Background())
}

// OpenVault has the owner asked to open a vault, to reach target ("" for no one in particular).
func (b *Backend) OpenVault(name, target string) (vault.State, error) {
	if b.w.Vault == nil {
		return b.Vault(), errors.New("credential-vault isn't installed on this Mac")
	}
	reason := "use its clusters for your agents"
	if target != "" {
		reason = "reach target " + target + " for your agents"
	}
	err := b.w.Vault.Open(context.Background(), name, reason)
	if err == nil {
		go b.refresh(context.Background())
	}
	return b.Vault(), err
}

// closedVault is the vault a context's credentials are in, if that is closed now. credential-vault puts its
// name before the contexts it stands in for: "dev/my-cluster".
func (b *Backend) closedVault(ref target.Ref) string {
	name, _, ok := strings.Cut(ref.Context, "/")
	if b.w.Vault == nil || !ok {
		return ""
	}
	for _, v := range b.Vault().Vaults {
		if v.Name == name && !v.Open {
			return name
		}
	}
	return ""
}

func (b *Backend) Targets() []TargetView {
	refs := b.st.get().Targets
	out := make([]TargetView, len(refs))
	var wg sync.WaitGroup
	for i, ref := range refs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = b.targetView(ref)
		}()
	}
	wg.Wait()
	return out
}

func (b *Backend) targetView(ref target.Ref) TargetView {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	v := TargetView{Ref: ref, Checked: time.Now().Format(time.RFC3339)}
	t, err := b.fl.get(ctx, ref)
	if err != nil {
		v.Error, v.Vault = err.Error(), b.closedVault(ref)
		return v
	}
	v.Size = t.DefaultSize()
	h, err := t.Health(ctx)
	if err != nil {
		v.Error, v.Vault = err.Error(), b.closedVault(ref)
	} else if !h.Reachable {
		v.Error, v.Vault = h.Message, b.closedVault(ref)
	}
	v.Health = h
	if h.DefinitionInstalled {
		if list, err := t.ListAgents(ctx, ""); err == nil {
			v.Agents = len(list)
		}
	}
	return v
}

func (b *Backend) ConfigFiles() []ConfigFile { return b.w.Discover.Known() }

// PickConfigFile opens a file dialog and reads the contexts of the file chosen.
func (b *Backend) PickConfigFile() (ConfigFile, error) {
	app := application.Get()
	if app == nil {
		return ConfigFile{}, errors.New("no window")
	}
	path, err := app.Dialog.OpenFile().SetTitle("Choose a kvo config or kubeconfig").ShowHiddenFiles(true).CanChooseFiles(true).PromptForSingleSelection()
	if err != nil || path == "" {
		return ConfigFile{}, err
	}
	return b.w.Discover.Read(path)
}

// ConfigsAt reads the config at a path the user typed, or those in it when it is a folder.
func (b *Backend) ConfigsAt(path string) ([]ConfigFile, error) { return b.w.Discover.At(path) }

func (b *Backend) AddTarget(file ConfigFile, context string) (Settings, error) {
	return b.st.update(func(s *Settings) {
		taken := map[string]bool{}
		for _, r := range s.Targets {
			if r.Config == file.Path && r.Context == context {
				return
			}
			taken[r.Name] = true
		}
		// "dev/home" of credential-vault, or a cloud's long name with the cluster's at the end.
		name := context[strings.LastIndex(context, "/")+1:]
		if name == "" || taken[name] {
			name = context
		}
		if taken[name] {
			name = context + "-" + file.Platform
		}
		for base, i := name, 2; taken[name]; i++ {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		s.Targets = append(s.Targets, target.Ref{Name: name, Platform: file.Platform, Config: file.Path, Context: context})
	})
}

// AddComputer adds this computer, whose sessions are the owner's own.
func (b *Backend) AddComputer() (Settings, error) { return b.ShowProgram("claude", true) }

// ShowProgram adds the owner's sessions in one program of this computer, by its kind, or takes them away again.
func (b *Backend) ShowProgram(kind string, shown bool) (Settings, error) {
	if shown {
		if err := local.Missing(kind); err != nil {
			return b.st.get(), err
		}
	}
	var no error
	s, err := b.st.update(func(s *Settings) {
		i := slices.IndexFunc(s.Targets, isComputer)
		if i < 0 && !shown {
			return
		}
		ref := local.Ref()
		if i >= 0 {
			ref = s.Targets[i]
		} else if kind != "claude" {
			ref.Context = kind
		}
		if ref, no = local.With(ref, kind, shown); no != nil {
			return
		}
		if i < 0 {
			s.Targets = append(s.Targets, ref)
		} else {
			s.Targets[i] = ref
		}
	})
	if err == nil {
		err = no
	}
	b.fl.forgetWorkspaces()
	return s, err
}

// StopSession ends what a session of this computer is doing, where its program lets others do that. The session stays.
func (b *Backend) StopSession(p PaneRef) error {
	sc, err := b.sessions(p)
	if err != nil {
		return err
	}
	defer sc.Close()
	if s, ok := sc.(target.Starter); !ok || !s.Starts() {
		return errors.New("that can only be stopped in its own program")
	}
	err = sc.Stop(context.Background(), p.Session)
	var in *target.ConsoleError
	if errors.As(err, &in) {
		if id := b.runs.Of(in.PID); id != "" {
			err = b.runs.Write(id, "\x1b") // Esc, as you would press it there
		}
	}
	go b.refresh(context.Background())
	return err
}

// Link is the state of Ask Shalom Link in the owner's Claude: missing, old or installed.
func (b *Backend) Link() string { return claude.LinkState(b.w.ClaudeDir) }

// InstallLink installs it or brings it up to date, RemoveLink takes it away; both say the state it is in then.
func (b *Backend) InstallLink() (string, error) {
	err := claude.InstallLink(b.w.ClaudeDir)
	return b.Link(), err
}

func (b *Backend) RemoveLink() (string, error) {
	err := claude.RemoveLink(b.w.ClaudeDir)
	return b.Link(), err
}

func (b *Backend) RemoveTarget(name string) (Settings, error) {
	b.fl.forget(name)
	return b.st.update(func(s *Settings) {
		out := s.Targets[:0]
		for _, r := range s.Targets {
			if r.Name != name {
				out = append(out, r)
			}
		}
		s.Targets = out
	})
}

func (b *Backend) InstallDefinition(name string) (TargetView, error) {
	ref, ok := b.ref(name)
	if !ok {
		return TargetView{}, fmt.Errorf("no target %q", name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	t, err := b.fl.get(ctx, ref)
	if err != nil {
		return TargetView{}, err
	}
	if err := t.InstallDefinition(ctx); err != nil {
		return b.targetView(ref), err
	}
	return b.targetView(ref), nil
}

func (b *Backend) Hosts(name string) ([]target.Host, error) {
	ref, ok := b.ref(name)
	if !ok {
		return nil, fmt.Errorf("no target %q", name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	t, err := b.fl.get(ctx, ref)
	if err != nil {
		return nil, err
	}
	return t.Hosts(ctx)
}

func (b *Backend) ref(name string) (target.Ref, bool) {
	for _, r := range b.st.get().Targets {
		if r.Name == name {
			return r, true
		}
	}
	return target.Ref{}, false
}

// ---- agents ----

type CreateAgentRequest struct {
	Target    string `json:"target"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Program   string `json:"program"`
	Host      string `json:"host,omitempty"`  // by name
	Label     string `json:"label,omitempty"` // key=value
	// Pick is the model for its sessions; nil: the program's own.
	Pick *session.ModelPick `json:"pick,omitempty"`
	// Size: what is empty is the target's default.
	Size v1.Size `json:"size"`
}

func (b *Backend) CreateAgent(req CreateAgentRequest) (AgentView, error) {
	req.Name, req.Namespace = strings.TrimSpace(req.Name), strings.TrimSpace(req.Namespace)
	if req.Name == "" || req.Program == "" {
		return AgentView{}, errors.New("name and program are required")
	}
	if req.Namespace == "" {
		req.Namespace = v1.AgentsNamespace
	}
	if req.Namespace == v1.SystemNamespace {
		return AgentView{}, fmt.Errorf("%s is Ask Shalom's own namespace; pick another", v1.SystemNamespace)
	}
	ref, ok := b.ref(req.Target)
	if !ok {
		return AgentView{}, fmt.Errorf("no target %q", req.Target)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	t, err := b.fl.get(ctx, ref)
	if err != nil {
		return AgentView{}, err
	}
	a := v1.Agent{
		APIVersion: v1.APIVersion, Kind: v1.Kind,
		Metadata: v1.ObjectMeta{Name: req.Name, Namespace: req.Namespace},
		Spec:     v1.AgentSpec{Program: v1.ProgramSpec{Kind: req.Program}},
	}
	if req.Pick != nil && req.Pick.Model != "" {
		if prog, ok := program.Get(req.Program); ok {
			a.Spec.Program = prog.Use(a.Spec.Program, *req.Pick)
		}
	}
	if err := a.Spec.SetSize(req.Size); err != nil {
		return AgentView{}, err
	}
	switch {
	case req.Host != "":
		a.Spec.Placement = &v1.Placement{Host: req.Host}
	case req.Label != "":
		k, v, _ := strings.Cut(req.Label, "=")
		a.Spec.Placement = &v1.Placement{Selector: map[string]string{k: v}}
	}
	if _, err := t.CreateAgent(ctx, a); err != nil {
		return AgentView{}, err
	}
	go b.refresh(context.Background())
	for _, v := range b.fl.agentsOn(ctx, ref) {
		if v.Name == req.Name && v.Namespace == req.Namespace {
			return v, nil
		}
	}
	return AgentView{Target: ref.Name, Namespace: req.Namespace, Name: req.Name, Program: req.Program, ProgramLabel: ProgramLabel(req.Program)}, nil
}

// ResizeAgent changes the fields size has. The agent starts again, whatever its sessions are doing: the
// window has asked.
func (b *Backend) ResizeAgent(p PaneRef, size v1.Size) error {
	ref, ok := b.ref(p.Target)
	if !ok {
		return fmt.Errorf("no target %q", p.Target)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	t, err := b.fl.get(ctx, ref)
	if err != nil {
		return err
	}
	if err := t.Resize(ctx, target.AgentRef{Namespace: p.Namespace, Name: p.Agent}, size); err != nil {
		return err
	}
	b.refresh(ctx)
	return nil
}

// ShalomContext is how full Shalom's own model's context was in the last turn, and how much fits.
func (b *Backend) ShalomContext() session.Context {
	b.mu.Lock()
	defer b.mu.Unlock()
	return session.Context{Used: b.tokens, Max: b.model.Capabilities().ContextTokens}
}

func (b *Backend) Agents() []AgentView {
	return b.agents(context.Background())
}

// AddWorkspace makes a folder for sessions on an agent, or starts to clone a repo into one.
func (b *Backend) AddWorkspace(p PaneRef, req session.WorkspaceRequest) (session.Workspace, error) {
	sc, err := b.sessions(p)
	if err != nil {
		return session.Workspace{}, err
	}
	defer sc.Close()
	w, err := sc.AddWorkspace(context.Background(), req)
	b.fl.forgetWorkspaces()
	go b.refresh(context.Background())
	return w, err
}

// StartSession starts a session in a workspace ("" is the agent's own folder), on the agent's model or,
// with pick, its own.
func (b *Backend) StartSession(p PaneRef, prompt, workspace string, pick *session.ModelPick) (PaneRef, error) {
	sc, err := b.sessions(p)
	if err != nil {
		return p, err
	}
	defer sc.Close()
	s, err := sc.Start(context.Background(), session.StartRequest{Name: p.Session, Prompt: prompt, Workspace: workspace, Pick: pick})
	if err != nil {
		return p, err
	}
	p.Session = s.Name
	b.setFocus(p)
	go b.refresh(context.Background())
	return p, nil
}

// ---- chat ----

func (b *Backend) Chat() []ChatEntry {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]ChatEntry(nil), b.chat...)
}

// Send is a message to Shalom. It returns your entry and Shalom's answer.
func (b *Backend) Send(text string) ([]ChatEntry, error) {
	b.mu.Lock()
	d := b.dictated
	b.dictated = heardWords{}
	b.mu.Unlock()
	var tm Timing
	if d.text != "" && strings.Contains(text, d.text) {
		tm.Heard = d.took.Milliseconds()
	}
	return b.send(text, tm)
}

func (b *Backend) send(text string, tm Timing) ([]ChatEntry, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	me := b.entry("you", text, nil, nil)
	b.emit(EventChat, me) // shown at once; the answer can take a while
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	b.mu.Lock()
	b.asks++
	n := b.asks
	if b.asking == nil {
		b.asking = map[int]context.CancelFunc{}
	}
	b.asking[n] = cancel
	b.mu.Unlock()
	b.emit(EventThinking, true)
	t0 := time.Now()
	reply, err := b.runTurn(ctx, text, &tm)
	tm.Route = time.Since(t0).Milliseconds()
	b.mu.Lock()
	delete(b.asking, n)
	left := len(b.asking) > 0
	b.mu.Unlock()
	b.emit(EventThinking, left)
	if errors.Is(err, context.Canceled) {
		reply = b.entry("shalom", "Stopped.", nil, nil)
	} else if err != nil {
		reply = b.entry("shalom", "Something went wrong: "+err.Error(), nil, nil)
	}
	reply = b.timed(reply, tm)
	go b.refresh(context.Background())
	b.aloud(reply.ID, func() string { return reply.Text })
	return []ChatEntry{me, reply}, nil
}

// StopShalom gives up on what Shalom is thinking about. What it already passed on to an agent stays.
func (b *Backend) StopShalom() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, cancel := range b.asking {
		cancel()
	}
}

// SendDirect skips Shalom: your words go straight to one session. Not while it asks for approval: its
// menu would take the first letter or digit as a choice.
func (b *Backend) SendDirect(p PaneRef, text string) error { return b.sendDirect(p, text, false) }

// SendLater has a session of this computer read it once it is done with what it is doing.
func (b *Backend) SendLater(p PaneRef, text string) error { return b.sendDirect(p, text, true) }

// SendNow has a session read one of those at its next step after all.
func (b *Backend) SendNow(p PaneRef, text string) error {
	sc, err := b.sessions(p)
	if err != nil {
		return err
	}
	defer sc.Close()
	if l, ok := sc.(target.Later); ok {
		return l.SendNow(context.Background(), p.Session, text)
	}
	return errors.New("only sessions of this computer can do that")
}

func (b *Backend) sendDirect(p PaneRef, text string, later bool) error {
	if _, s, err := b.pick(context.Background(), p); err != nil {
		return err
	} else if s.State == "needs-you" {
		return fmt.Errorf("%s is waiting for your answer first: approve it or not", b.called(p))
	}
	b.working(p, time.Now())
	err := b.typeIn(p, text, later)
	if err != nil {
		b.mu.Lock()
		delete(b.given, paneKey(p))
		b.mu.Unlock()
	}
	return err
}

// SendToAgent sends to the session of an agent that fits (pick), else its newest, else a new one, and
// says which.
func (b *Backend) SendToAgent(p PaneRef, text string) (PaneRef, error) {
	p.Session = ""
	if ref, _ := b.ref(p.Target); isComputer(ref) {
		return p, errors.New("open the session you mean first: these are your own, and Ask Shalom doesn't guess between them")
	}
	to, _, err := b.pick(context.Background(), p)
	if err == nil {
		return to, b.SendDirect(to, text)
	}
	if !errors.Is(err, errNoOneSession) {
		return p, err
	}
	sc, err := b.sessions(p)
	if err != nil {
		return p, err
	}
	list, err := sc.List(context.Background())
	sc.Close()
	if err != nil {
		return p, err
	}
	if len(list) == 0 {
		p.Session = "main"
		return b.StartSession(p, text, "", nil)
	}
	p.Session = slices.MaxFunc(list, func(a, b session.Session) int { return a.Started.Compare(b.Started) }).Name
	return p, b.SendDirect(p, text)
}

// TypeInTerminal types into a session as it is, for someone looking at its terminal.
func (b *Backend) TypeInTerminal(p PaneRef, text string) error { return b.typeIn(p, text, false) }

func (b *Backend) typeIn(p PaneRef, text string, later bool) error {
	sc, err := b.sessions(p)
	if err != nil {
		return err
	}
	defer sc.Close()
	b.setFocus(p)
	send := sc.Send
	if l, ok := sc.(target.Later); ok && later {
		send = l.SendLater
	}
	err = send(context.Background(), p.Session, text)
	go b.refresh(context.Background())
	if err == nil {
		b.turnedTo(p)
		b.aloud(paneKey(p), func() string {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
			defer cancel()
			leave := b.willSay(paneKey(p))
			defer leave(false)
			if s, err := b.waitTurn(ctx, p); err != nil || s.State != "done" && s.State != "idle" {
				return ""
			}
			leave(true)
			return b.lastAnswer(ctx, p)
		})
	}
	return err
}

// Answer approves or declines what a session asks, from the buttons in the chat.
func (b *Backend) Answer(entryID string, approve bool) (ChatEntry, error) {
	b.mu.Lock()
	var ask *AskView
	for i := range b.chat {
		if b.chat[i].ID == entryID && b.chat[i].Ask != nil {
			ask = b.chat[i].Ask
		}
	}
	b.mu.Unlock()
	if ask == nil {
		return ChatEntry{}, fmt.Errorf("nothing to answer in %s", entryID)
	}
	p := PaneRef{Target: ask.Target, Namespace: ask.Namespace, Agent: ask.Agent, Session: ask.Session}
	sc, err := b.sessions(p)
	if err != nil {
		return ChatEntry{}, err
	}
	defer sc.Close()
	if err := sc.Answer(context.Background(), p.Session, approve); err != nil {
		return ChatEntry{}, err
	}
	b.mu.Lock()
	ask.Answered = map[bool]string{true: "approved", false: "declined"}[approve]
	b.mu.Unlock()
	word := map[bool]string{true: "Approved", false: "Told it not yet"}[approve]
	r := ask.Route
	r.Dir = "to"
	go b.refresh(context.Background())
	return b.entry("shalom", word+".", &r, nil), nil
}

// ---- live pane ----

func (b *Backend) Focus() *PaneRef {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.focus
}

func (b *Backend) SetFocus(p PaneRef) { b.setFocus(p) }

func (b *Backend) setFocus(p PaneRef) {
	b.mu.Lock()
	b.focus = &p
	b.mu.Unlock()
	b.emit(EventFocus, p)
	if p.Session != "" && b.st.get().Current == nil {
		b.SetCurrent(p)
	}
}

type PaneOutput struct {
	PaneRef
	Lines []string `json:"lines"`
	State string   `json:"state"`
	Error string   `json:"error,omitempty"`
}

func (b *Backend) Output(p PaneRef, lines int) PaneOutput {
	out := PaneOutput{PaneRef: p}
	sc, err := b.sessions(p)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	defer sc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	o, err := sc.Output(ctx, p.Session, lines)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.Lines = o.Lines
	if ss, err := sc.List(ctx); err == nil {
		for _, s := range ss {
			if s.Name == p.Session {
				out.State = s.State
			}
		}
	}
	return out
}

func (b *Backend) sessions(p PaneRef) (target.SessionClient, error) {
	ref, ok := b.ref(p.Target)
	if !ok {
		return nil, fmt.Errorf("no target %q", p.Target)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	t, err := b.fl.get(ctx, ref)
	if err != nil {
		return nil, err
	}
	return t.Sessions(ctx, target.AgentRef{Namespace: p.Namespace, Name: p.Agent})
}

// ---- watching ----

// watch refreshes agents every few seconds, and has Shalom say so when a session finishes or
// starts needing you.
func (b *Backend) watch(ctx context.Context) {
	tk := time.NewTicker(2 * time.Second)
	defer tk.Stop()
	for {
		b.refresh(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
		}
	}
}

// working notes when a session was given something to do.
func (b *Backend) working(p PaneRef, at time.Time) {
	key := paneKey(p)
	b.takenUp(p)
	b.mu.Lock()
	defer b.mu.Unlock()
	if done := b.quiet[key]; done.After(at) { // it has finished already
		delete(b.quiet, key)
		r := &Route{Dir: "from", Target: p.Target, Namespace: p.Namespace, Agent: p.Agent, Session: p.Session}
		go func() { b.answered(p.Agent, p.Session, r, done.Sub(at), !b.isSaid(key)) }()
		return
	}
	b.given[key] = true
	if b.since[key].IsZero() || b.last[key] != "running" && b.last[key] != "needs-you" {
		b.since[key] = at
	}
}

// heardWords is what click to talk heard, and how long that took once you had stopped.
type heardWords struct {
	text string
	took time.Duration
}

func (b *Backend) timed(e ChatEntry, tm Timing) ChatEntry {
	e.Timing = &tm
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.chat {
		if b.chat[i].ID == e.ID {
			b.chat[i].Timing = &tm
		}
	}
	return e
}

// willSay keeps the watcher from saying a session's answer as well. The function it gives ends that; have:
// the answer came and is being said. Only its first call counts.
func (b *Backend) willSay(key string) func(have bool) {
	b.mu.Lock()
	b.waiters[key]++
	b.mu.Unlock()
	var once sync.Once
	return func(have bool) {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			if b.waiters[key]--; b.waiters[key] == 0 {
				delete(b.waiters, key)
			}
			if have {
				b.said[key] = time.Now()
			}
		})
	}
}

// isSaid: somebody is waiting to say this session's answer, or has just had it.
func (b *Backend) isSaid(key string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.waiters[key] > 0 || time.Since(b.said[key]) < 10*time.Second
}

// answered says what an agent came back with, not only that it did. aloud: no call is saying it.
func (b *Backend) answered(agent, name string, r *Route, took time.Duration, aloud bool) {
	who := b.called(PaneRef{Target: r.Target, Agent: agent, Session: name})
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	full := b.lastAnswer(ctx, PaneRef{Target: r.Target, Namespace: r.Namespace, Agent: agent, Session: name})
	text := gist(full)
	if text == "" {
		text = who + " answered."
		if who != name {
			text = agent + " answered in " + name + "."
		}
		full = text
	} else {
		full = who + " answered. " + full
	}
	e := b.entry("shalom", text, r, nil)
	if took > 0 {
		e = b.timed(e, Timing{Agent: took.Milliseconds()})
	}
	b.emit(EventChat, e)
	if aloud {
		b.tell(e.ID, full)
	}
}

// hasStarted is true once for an agent that was starting. It waits a little for word on whether the
// agent is signed in, which comes just after.
func (b *Backend) hasStarted(a AgentView) bool {
	key := a.Target + "/" + a.Namespace + "/" + a.Name
	b.mu.Lock()
	defer b.mu.Unlock()
	switch at, was := b.starting[key]; {
	case a.Phase == string(v1.PhasePending):
		b.starting[key] = time.Time{}
	case a.Phase != string(v1.PhaseReady) || !was:
	case at.IsZero() && a.Login == "":
		b.starting[key] = time.Now()
	case a.Login != "" || time.Since(at) > 15*time.Second:
		delete(b.starting, key)
		return true
	}
	return false
}

func (b *Backend) started(a AgentView) {
	r := &Route{Dir: "from", Target: a.Target, Namespace: a.Namespace, Agent: a.Name}
	text := a.Name + " has started."
	var ask *AskView
	if a.Login == "missing" || a.Login == "expired" {
		text += " It needs you to sign in to " + a.ProgramLabel + "."
		ask = &AskView{Route: *r, Question: "sign in: " + a.ProgramLabel} // the chat shows a Sign in button
	}
	e := b.entry("shalom", text, r, ask)
	b.emit(EventChat, e)
	b.tell(e.ID, text)
}

func (b *Backend) refresh(ctx context.Context) {
	agents := b.agents(ctx)
	b.emit(EventAgents, agents)
	b.judge(ctx, agents)
	b.follow(ctx, agents)
	b.comeBack(agents)
	b.remind(agents)
	for _, a := range agents {
		if b.hasStarted(a) {
			b.started(a)
		}
		for _, s := range a.Sessions {
			key := a.Target + "/" + a.Namespace + "/" + a.Name + "/" + s.Name
			b.mu.Lock()
			prev, seen := b.last[key]
			b.last[key] = s.State
			mine := b.given[key]
			var took time.Duration
			switch at := b.since[key]; {
			case s.State == "running" && prev != "running" && prev != "needs-you":
				delete(b.said, key)
				if at.IsZero() && seen {
					b.since[key] = time.Now()
				}
			case s.State != "running" && s.State != "needs-you" && seen && prev != s.State:
				if !at.IsZero() {
					took = time.Since(at)
				}
				delete(b.since, key)
				delete(b.given, key)
				if a.Computer && !mine {
					b.quiet[key] = time.Now()
				}
			}
			b.mu.Unlock()
			if !seen || prev == s.State {
				continue
			}
			if a.Computer && !mine {
				continue // the owner's own work in Claude, no news from Ask Shalom
			}
			if s.Snoozed > 0 {
				continue // told when it is back
			}
			r := &Route{Dir: "from", Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: s.Name}
			switch s.State {
			case "done", "idle":
				if prev == "running" {
					go b.answered(a.Name, s.Name, r, took, !b.isSaid(key))
				}
			case "needs-you":
				ask := &AskView{Route: *r, Question: s.Ask}
				if s.AskThere {
					ask = nil // it is answered in the program itself
				}
				e := b.entry("shalom", a.Name+" needs you: "+s.Ask, r, ask)
				b.emit(EventChat, e)
				if !b.isSaid(key) {
					b.tell(e.ID, a.Name+" needs you. "+session.Aloud(strings.TrimPrefix(s.Ask, signIn)))
				}
			case "failed":
				e := b.entry("shalom", s.Name+" on "+a.Name+" failed.", r, nil)
				b.emit(EventChat, e)
				if !b.isSaid(key) {
					b.tell(e.ID, e.Text)
				}
			}
		}
	}
}
