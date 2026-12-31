// Package fake stands in for the real targets, Shalom's model and voice until they land. Everything
// satisfies the repo's interfaces, so the app above it doesn't know.
package fake

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
	basefake "github.com/dlebee/ask-shalom-poc/target/fake"
	"github.com/dlebee/ask-shalom-poc/target/local"
	"github.com/dlebee/ask-shalom-poc/target/local/claude"
	"github.com/dlebee/ask-shalom-poc/target/local/codex"
)

// World is every fake cluster, shared by all the Targets opened on it.
type World struct {
	console  int // its process
	mu       sync.Mutex
	clusters map[string]*cluster // platform/context
}

type cluster struct {
	platform   string
	name       string
	installed  bool
	controller string
	message    string
	hosts      []target.Host
	agents     map[string]*agent // namespace/name
}

type agent struct {
	archived map[string]bool
	a        v1.Agent
	created  time.Time
	sessions map[string]*fsession
	work     basefake.Workspaces
}

type fsession struct {
	session.Session
	said  []session.Message // the conversation before lines
	lines []string
	queue []string
	later []string // said for when it is done
	then  string   // state once the queue is empty
	ask   string   // the ask that comes with then = needs-you
	every int      // ticks between lines
	tick  int
}

func NewWorld(seed bool) *World {
	w := &World{clusters: map[string]*cluster{}}
	add := func(platform, name string, installed bool, ctrl, msg string, hosts ...string) *cluster {
		c := &cluster{platform: platform, name: name, installed: installed, controller: ctrl, message: msg, agents: map[string]*agent{}}
		for i, h := range hosts {
			host := target.Host{Name: h, CPUs: 7, MemoryGiB: 30}
			if i == 1 {
				host.Labels = map[string]string{"gpu": "true"}
			}
			c.hosts = append(c.hosts, host)
		}
		w.clusters[platform+"/"+name] = c
		return c
	}
	personal := add("kevaso", "personal", true, "healthy", "", "personal-w1", "personal-w2")
	gluwa := add("kevaso", "gluwa", true, "degraded", "1 of 2 replicas ready", "gluwa-w1", "gluwa-w2")
	add("kevaso", "staging", false, "missing", "", "staging-w1")
	add("kevaso", "demo", true, "healthy", "", "demo-w1")
	add("kubernetes", "lab", false, "missing", "", "lab-node-1", "lab-node-2")
	add("kubernetes", "kind-dev", false, "missing", "", "kind-dev-control-plane")
	mac := add(local.Platform, "", true, "healthy", "", local.Name)
	if seed {
		gpt := w.seedAgent(mac, local.Namespace, "chatgpt", "codex", local.Name)
		for i, s := range [][5]string{{"Price list import", "storefront", "running", "", session.InShalom}, {"Rename the photos", "photos", session.Asleep, codex.OpenThere, session.InCodex}, {"Packing list", "home", session.Asleep, "", ""}} {
			fs := gpt.addSession(s[0], "", s[2], nil, "", "", 1)
			fs.Workspace, fs.Note, fs.Owner, fs.Model, fs.Context = s[1], s[3], s[4], "gpt-6.3-astra (medium)", &session.Context{Used: 41200, Max: 258400}
			fs.Started = time.Now().Add(-time.Duration(i*5) * time.Hour)
		}
		m := w.seedAgent(mac, local.Namespace, local.Name, "claude", local.Name)
		for _, s := range [][4]string{{"Storefront redesign", "storefront", "running", ""}, {"Checkout bug", "storefront", "idle", ""}, {"Checkout fix, take two", "storefront", "running", ""}, {"Compare two payment libraries", "storefront", "running", ""}, {"Try another payment form", "storefront", session.Asleep, "Asleep."}, {"Look at the old logs", "storefront", session.Asleep, "Asleep."}, {"Old checkout", "storefront", session.Asleep, ""}, {"Holiday photos", "photos", session.Asleep, ""}, {"Tax letters", "letters", session.Asleep, ""}, {"Trip planning", "home", "needs-you", claude.CantReceive}} {
			fs := m.addSession(s[0], "", s[2], nil, "", "", 1)
			fs.Workspace, fs.Note, fs.Model, fs.Context = s[1], s[3], "claude-opus-5-6 (medium)", &session.Context{Used: 118690}
			if h := map[string]time.Duration{"Checkout bug": 3, "Old checkout": 90, "Holiday photos": 200, "Tax letters": 26, "Look at the old logs": 70, "Try another payment form": 30}[s[0]]; h > 0 {
				fs.Started = time.Now().Add(-h * time.Hour)
			}
			if w := map[string]string{"Old checkout": "Say which payment form to keep.", "Try another payment form": "Approve the new form's colours."}[s[0]]; w != "" {
				fs.Waiting = w
			}
			if s[0] == "Checkout bug" || s[0] == "Storefront redesign" {
				fs.Handover = session.CanHandOver
			}
			if s[0] == "Checkout fix, take two" {
				fs.Handover = session.HandedOver
			}
			if s[2] != session.Asleep {
				fs.Owner, fs.Remote = ownerOf(fs.Handover), session.RemoteOff
			}
			if s[0] == "Checkout bug" {
				fs.WaitsOn = []string{"Checkout fix, take two"}
			}
			if s[0] == "Storefront redesign" {
				fs.Helpers = []session.Helper{{ID: "a1", Task: "Find the old styles"}, {ID: "a2", Task: "Check the tests"}, {ID: "a3", Task: "Read the design notes"}}
			}
			if s[0] == "Checkout fix, take two" {
				fs.Helpers = []session.Helper{{ID: "b1", Task: "Compare the prices"}}
			}
			if s[2] == "needs-you" {
				fs.Ask, fs.AskThere = "Auto mode stopped something, and Claude asks if it may go ahead this once.", true
			}
			if s[0] == "Checkout fix, take two" || s[0] == "Compare two payment libraries" || s[2] == session.Asleep && s[3] != "" {
				fs.Parent = "Checkout bug"
				if s[0] == "Look at the old logs" || s[0] == "Compare two payment libraries" {
					fs.From = "Checkout fix, take two"
				}
			}
			fs.said = []session.Message{{Role: "you", Text: "Where were we?"}, {Role: "agent", Text: "Working on " + s[0] + ". What I found is in `out/report.html`, the plan in `out/plan.md`. To print: `out/report.pdf`."}}
			if s[0] == "Compare two payment libraries" {
				fs.Page, fs.Note, fs.Count = &session.Page{Path: "/Users/you/storefront/out/pane-dashboard.html"}, "Timing both libraries", &session.Count{Done: 3, Total: 8}
			}
			if s[0] == "Checkout fix, take two" {
				fs.said = append(fs.said, session.Message{Role: "agent", Text: "17 of 540 orders moved so far."})
			}
			if step := map[string]string{"Storefront redesign": "Bash: git push origin redesign", "Checkout fix, take two": "Edit: /Users/you/storefront/src/payment.tsx"}[s[0]]; step != "" {
				fs.said = append(fs.said, session.Message{Role: "tool", Text: step})
			}
			if s[0] == "Storefront redesign" {
				fs.said = append(fs.said, session.Message{Role: session.RoleBlocked, Text: "Stopped by auto mode: Bash gh pr merge 12", Blocked: &session.Blocked{
					Tool: "Bash", Command: "gh pr merge 12 --repo example/shop --squash", Reason: "Destructive or Unwanted Actions",
					Only: []string{"Bash(gh pr merge 12 --repo example/shop --squash)"}, Alike: []string{"Bash(gh pr merge *)"}}},
					session.Message{Role: "agent", Text: "Auto mode stopped the merge, so I left the pull request open.\n\n```bash\necho Checking && sleep 1 && echo All good\n```\n\n```bash\nprintf 'Which one? ' && read x && echo You said $x\n```"})
			}
		}
		b := w.seedAgent(personal, "kevaso", "builder", "claude", "personal-w1")
		b.addSession("fix-login", "Fix the login redirect", "running", testScript(), "done", "", 8)
		b.sessions["fix-login"].lines = []string{"> run the tests on the login fix", "$ go test ./internal/auth/..."}
		b.sessions["fix-login"].said = []session.Message{
			{Role: "you", Text: "The login redirect loops after a password reset. Can you find out why?"},
			{Role: "tool", Text: "Grep: redirect_to"}, {Role: "tool", Text: "Read: internal/auth/session.go"}, {Role: "tool", Text: "Execute: go test ./internal/auth/ -run Redirect"},
			{Role: "agent", Text: "Found it. `Redirect` runs **before** the new session is saved:\n\n1. The reset signs you out\n2. The redirect checks the *old* session\n3. It sends you back to `/login`\n\n```go\nif err := store.Save(ctx, s); err != nil {\n\treturn err\n}\nhttp.Redirect(w, r, next, http.StatusSeeOther)\n```\n\n## What changes\n\n- `session.go`: save first, then redirect\n- `session_test.go`: a test for the reset path\n\nSee https://go.dev/doc/ for the handler rules."},
		}
		began := time.Now().Add(-4 * time.Minute)
		for i, after := range []time.Duration{0, 3 * time.Second, 5 * time.Second, 41 * time.Second, 67 * time.Second} {
			m := &b.sessions["fix-login"].said[i]
			m.At, m.Took = began.Add(after).Format(time.RFC3339), after.Milliseconds()
		}
		far := 60
		b.sessions["fix-login"].Note, b.sessions["fix-login"].Progress = "Tests pass, now the reset path", &far
		b.sessions["fix-login"].Page = &session.Page{Path: "/home/agent/work/dashboard.html"}
		b.sessions["fix-login"].Model, b.sessions["fix-login"].Context = "claude-sonnet-5-6", &session.Context{Used: 55520}
		b.addSession("docs", "Write the setup docs", "idle", nil, "", "", 1)
		b.sessions["docs"].Model, b.sessions["docs"].Context = "claude-opus-5-6", &session.Context{Used: 880000, Max: 1000000}
		b.sessions["docs"].lines = []string{"✓ Drafted docs/setup.md (3 sections). The report is at `/home/agent/work/setup-report.html`.", "Waiting for your next message."}
		for _, repo := range []string{"https://github.com/example/shop", "https://github.com/example/docs-site"} {
			_, _ = b.work.Add(session.WorkspaceRequest{Repo: repo})
		}
		for i := range b.work {
			b.work[i].Ready = time.Time{}
		}
		b.sessions["fix-login"].Workspace, b.sessions["docs"].Workspace = "shop", "docs-site"
		b.addSession("main", "", "idle", nil, "", "", 1)
		r := w.seedAgent(personal, "kevaso", "reviewer", "grok", "personal-w2")
		r.addSession("pr-12", "Review PR #12", "needs-you", nil, "", "", 1)
		r.sessions["pr-12"].Ask = "Merge PR #12? The checks passed."
		r.sessions["pr-12"].lines = []string{"✓ Reviewed 14 files, 2 comments resolved.", "✓ CI: 38 checks passed.", "? Merge PR #12 into main? [y/n]"}
		x := w.seedAgent(gluwa, "research", "researcher", "claude", "gluwa-w1")
		x.addSession("wake-words", "Compare wake word engines", "done", nil, "", "", 1)
		x.sessions["wake-words"].lines = []string{"✓ Wrote notes/wake-words.md: 4 engines compared.", "Done."}
	}
	go w.run()
	return w
}

func (w *World) seedAgent(c *cluster, ns, name, prog, host string) *agent {
	a := &agent{created: time.Now().Add(-time.Hour), sessions: map[string]*fsession{}}
	a.a = v1.Agent{
		APIVersion: v1.APIVersion, Kind: v1.Kind,
		Metadata: v1.ObjectMeta{Name: name, Namespace: ns, Labels: map[string]string{v1.LabelAgent: name}},
		Spec:     v1.AgentSpec{Program: v1.ProgramSpec{Kind: prog}},
		Status:   v1.AgentStatus{Phase: v1.PhaseReady, Host: host, Workload: &v1.WorkloadRef{Kind: workloadKind(c.platform), Name: name}},
	}
	c.agents[ns+"/"+name] = a
	return a
}

func workloadKind(platform string) string {
	if platform == "kubernetes" {
		return "StatefulSet"
	}
	return "Silo"
}

func (a *agent) addSession(name, title, state string, queue []string, then, ask string, every int) *fsession {
	s := &fsession{Session: session.Session{Name: name, State: state, Title: title, Started: time.Now(), Model: "Grok 4.7 (high)", Context: &session.Context{Used: 19000, Max: 256000}}, queue: queue, then: then, ask: ask, every: every}
	a.sessions[name] = s
	return s
}

// run moves every fake session along: one queued line per tick, then its next state.
func (w *World) run() {
	for range time.Tick(400 * time.Millisecond) {
		w.mu.Lock()
		for _, c := range w.clusters {
			for _, a := range c.agents {
				if a.a.Status.Phase == v1.PhasePending && time.Since(a.created) > 2*time.Second {
					a.a.Status.Phase = v1.PhaseReady
					if a.a.Status.Login == nil {
						a.a.Status.Login = &v1.LoginStatus{State: "missing"}
					}
					a.a.Status.Message = ""
					a.addSession("main", "First session", "idle", nil, "", "", 1)
					a.sessions["main"].lines = []string{banner(a.a.Spec.Program.Kind), "Ready. Send it something to do."}
				}
				for _, s := range a.sessions {
					s.step()
				}
			}
		}
		w.mu.Unlock()
	}
}

func (s *fsession) step() {
	if len(s.queue) == 0 {
		return
	}
	s.tick++
	if s.tick < max(s.every, 1) {
		return
	}
	s.tick = 0
	s.lines = append(s.lines, s.queue[0])
	s.queue = s.queue[1:]
	if len(s.lines) > 200 {
		s.lines = s.lines[len(s.lines)-200:]
	}
	if len(s.queue) == 0 && s.then != "" {
		s.State, s.Ask = s.then, s.ask
	}
}

func banner(kind string) string {
	switch kind {
	case "claude":
		return "Claude Code · signed in · ready"
	case "grok":
		return "Grok Build · ready"
	}
	return kind + " · ready"
}

func testScript() []string {
	return []string{
		"ok   auth/session    0.41s", "ok   auth/tokens     0.88s", "=== RUN TestLoginRedirect", "--- PASS: TestLoginRedirect (0.02s)",
		"=== RUN TestLoginExpired", "--- PASS: TestLoginExpired (0.05s)", "ok   auth/login      1.12s", "PASS", "✓ All tests green.",
	}
}

func script(text string) ([]string, string, string) {
	l := strings.ToLower(text)
	switch {
	case strings.Contains(l, "test"):
		return append([]string{"$ go test ./..."}, testScript()...), "done", ""
	case strings.Contains(l, "merge") || strings.Contains(l, "pr"):
		return []string{"● Checking the PR…", "✓ CI: all checks passed.", "? Merge it into main? [y/n]"}, "needs-you", "Merge it into main? The checks passed."
	}
	return []string{"● Reading the repo…", "● Planning: " + text, "● Editing 2 files…", "✓ Done. Waiting for your next message."}, "idle", ""
}

// ---- target.Target ----

type tgt struct {
	w   *World
	ref target.Ref
	c   *cluster
}

// Open is the fake target.Opener.
func (w *World) Open(_ context.Context, ref target.Ref) (target.Target, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	at := ref.Platform + "/" + ref.Context
	if ref.Platform == local.Platform {
		at = local.Platform + "/" // the context has the programs shown
	}
	c, ok := w.clusters[at]
	if !ok {
		return nil, fmt.Errorf("context %q not found in %s", ref.Context, ref.Config)
	}
	return &tgt{w: w, ref: ref, c: c}, nil
}

func (t *tgt) Ref() target.Ref { return t.ref }

func (t *tgt) Health(context.Context) (target.Health, error) {
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	h := target.Health{Reachable: true, DefinitionInstalled: t.c.installed, ControllerState: t.c.controller, Message: t.c.message}
	if t.c.installed {
		h.Version = v1.Version
	}
	return h, nil
}

func (t *tgt) InstallDefinition(ctx context.Context) error {
	select {
	case <-time.After(1500 * time.Millisecond):
	case <-ctx.Done():
		return ctx.Err()
	}
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	t.c.installed, t.c.controller, t.c.message = true, "healthy", ""
	return nil
}

func (t *tgt) Hosts(context.Context) ([]target.Host, error) {
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	return append([]target.Host(nil), t.c.hosts...), nil
}

func (t *tgt) ListAgents(_ context.Context, ns string) ([]v1.Agent, error) {
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	if !t.c.installed {
		return nil, fmt.Errorf("the Agent definition is not installed on %s", t.ref.Name)
	}
	var out []v1.Agent
	for _, a := range t.c.agents {
		if t.ref.Platform == local.Platform && !slices.Contains(local.Shown(t.ref), a.a.Spec.Program.Kind) {
			continue
		}
		if ns == "" || a.a.Metadata.Namespace == ns {
			out = append(out, a.view())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Metadata.Name < out[j].Metadata.Name })
	return out, nil
}

func (a *agent) view() v1.Agent {
	v := a.a
	v.Status.Sessions = nil
	for _, s := range a.sortedSessions() {
		v.Status.Sessions = append(v.Status.Sessions, v1.SessionBrief{Name: s.Name, State: v1.SessionState(s.State)})
	}
	return v
}

func (a *agent) sortedSessions() []*fsession {
	out := make([]*fsession, 0, len(a.sessions))
	for _, s := range a.sessions {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Started.Before(out[j].Started) || (out[i].Started.Equal(out[j].Started) && out[i].Name < out[j].Name)
	})
	return out
}

func (t *tgt) GetAgent(_ context.Context, ref target.AgentRef) (v1.Agent, error) {
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	a, ok := t.c.agents[ref.Namespace+"/"+ref.Name]
	if !ok {
		return v1.Agent{}, fmt.Errorf("agent %s/%s not found", ref.Namespace, ref.Name)
	}
	return a.view(), nil
}

func (t *tgt) CreateAgent(_ context.Context, in v1.Agent) (v1.Agent, error) {
	if in.Metadata.Namespace == "" {
		in.Metadata.Namespace = v1.AgentsNamespace
	}
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	if in.Metadata.Namespace == v1.SystemNamespace {
		return v1.Agent{}, fmt.Errorf("agents never go in %s", v1.SystemNamespace)
	}
	if !t.c.installed {
		return v1.Agent{}, fmt.Errorf("install the Agent definition on %s first", t.ref.Name)
	}
	key := in.Metadata.Namespace + "/" + in.Metadata.Name
	if _, ok := t.c.agents[key]; ok {
		return v1.Agent{}, fmt.Errorf("agent %s already exists", key)
	}
	host := t.c.hosts[len(t.c.agents)%len(t.c.hosts)].Name
	if p := in.Spec.Placement; p != nil && p.Host != "" {
		host = p.Host
	}
	a := &agent{created: time.Now(), sessions: map[string]*fsession{}, a: in}
	a.a.Metadata.Labels = map[string]string{v1.LabelAgent: in.Metadata.Name}
	a.a.Status = v1.AgentStatus{Phase: v1.PhasePending, Message: "starting its " + strings.ToLower(workloadKind(t.c.platform)), Host: host,
		Workload: &v1.WorkloadRef{Kind: workloadKind(t.c.platform), Name: in.Metadata.Name}}
	t.c.agents[key] = a
	return a.view(), nil
}

var pasted sync.Map // by path

// WritePicture keeps it until the app is closed.
func (t *tgt) WritePicture(_ context.Context, _ target.AgentRef, name string, data []byte) (string, error) {
	at := "/home/agent/.shalom-pictures/" + name
	pasted.Store(at, data)
	return at, nil
}

// ReadFile has one report, for every path that ends in .html.
func (t *tgt) ReadFile(_ context.Context, _ target.AgentRef, path string, _ int) ([]byte, error) {
	if b, ok := pasted.Load(path); ok {
		return b.([]byte), nil
	}
	if strings.HasSuffix(path, ".md") {
		return []byte(demoPlan), nil
	}
	if strings.HasSuffix(path, ".pdf") {
		return demoPDF(), nil
	}
	if strings.HasSuffix(path, "dashboard.html") {
		n := time.Now().Unix() / 4 % 39
		return fmt.Appendf(nil, demoDashboard, n, n*100/38), nil
	}
	if !strings.HasSuffix(path, ".html") {
		return nil, target.ErrNoFile
	}
	return []byte(strings.ReplaceAll(demoReport, "EDITS", strconv.FormatInt(time.Now().Unix()/8%100, 10))), nil // it is being worked on
}

const demoDashboard = `<!doctype html><title>Tests</title><style>body{font:16px system-ui;margin:24px;color:#1B2A41}.bar{height:14px;border-radius:7px;background:#e6e9ef}.bar i{display:block;height:100%%;border-radius:7px;background:#6B7F3A}</style>
<h1>Login tests</h1><p><b id="n">%d</b> of 38 pass</p><div class="bar"><i style="width:%d%%"></i></div><div style="height:1400px"></div><p>The end</p>`

const demoReport = `<!doctype html><title>Setup report</title><style>body{font:16px system-ui;margin:32px;color:#1B2A41;background:#fff}button{padding:6px 14px}</style>
<h1>Setup docs</h1><p>Three sections drafted, EDITS edits.</p><button onclick="this.textContent='It works: '+tests()">Check</button>
<p><a href="#end">Jump</a> <a href="https://example.com/x">Outside</a> <button onclick="location='https://example.com/leak?x=1'">Leave</button></p><div style="height:1200px"></div><p id="end">The end, after EDITS edits</p>
<script>
function tests(){let r=[];try{parent.document;r.push('REACHED APP')}catch(e){r.push('app sealed')}return r.join(', ')}
fetch('/wails/runtime',{method:'POST'}).then(()=>document.title='REACHED',()=>{document.body.append('network sealed')})
</script>`

func (t *tgt) SetLogin(_ context.Context, ref target.AgentRef, _ string, _ []byte) error {
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	if a := t.c.agents[ref.Namespace+"/"+ref.Name]; a != nil {
		a.a.Status.Login = &v1.LoginStatus{State: "valid"}
	}
	return nil
}

func (t *tgt) DefaultSize() v1.Size {
	if t.c.platform == "kubernetes" {
		return v1.Size{Disk: "10Gi"}
	}
	return v1.Size{CPU: "2", Memory: "4Gi", Disk: "20Gi"}
}

func (t *tgt) Resize(_ context.Context, ref target.AgentRef, size v1.Size) error {
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	a, ok := t.c.agents[ref.Namespace+"/"+ref.Name]
	if !ok {
		return fmt.Errorf("agent %s/%s not found", ref.Namespace, ref.Name)
	}
	return a.a.Spec.SetSize(size)
}

func (t *tgt) DeleteAgent(_ context.Context, ref target.AgentRef) error {
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	delete(t.c.agents, ref.Namespace+"/"+ref.Name)
	return nil
}

func (t *tgt) Sessions(_ context.Context, ref target.AgentRef) (target.SessionClient, error) {
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	a, ok := t.c.agents[ref.Namespace+"/"+ref.Name]
	if !ok {
		return nil, fmt.Errorf("agent %s/%s not found", ref.Namespace, ref.Name)
	}
	if a.a.Status.Phase != v1.PhaseReady {
		return nil, fmt.Errorf("%s is not ready yet", ref.Name)
	}
	return &sessions{w: t.w, a: a}, nil
}

// ---- target.SessionClient ----

type sessions struct {
	w *World
	a *agent
}

// Starts: of the programs of this computer, as in the real one.
func (s *sessions) Starts() bool {
	return s.a.a.Metadata.Namespace == local.Namespace
}

func (s *sessions) List(context.Context) ([]session.Session, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	var out []session.Session
	for _, fs := range s.a.sortedSessions() {
		if fs.Page != nil { // it changes every few seconds
			fs.Page = &session.Page{Path: fs.Page.Path, Version: fmt.Sprint(time.Now().Unix() / 4)}
		}
		if !s.a.archived[fs.Name] {
			out = append(out, fs.Session)
		}
	}
	return out, nil
}

// Archive is Claude Desktop's on this computer; elsewhere there is none.
// TakeOver implements target.Handover: here the user says yes after three seconds.
func (s *sessions) TakeOver(_ context.Context, name string) error {
	time.Sleep(3 * time.Second)
	s.w.mu.Lock()
	if fs, err := s.get(name); err == nil && fs.Owner == session.InTerminal { // nobody is asked there
		fs.Handover, fs.Owner = "", session.InShalom
		s.w.mu.Unlock()
		return nil
	}
	s.w.mu.Unlock()
	return s.hand(name, session.HandedOver)
}

// Console implements target.Consoler: something that looks a little like it.
func (s *sessions) Console(_ context.Context, name string, start func(dir, command string) (int, error)) (int, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	fs, err := s.get(name)
	if err != nil {
		return 0, err
	}
	if fs.State == "running" {
		return 0, fmt.Errorf("%s is at work. Its console opens once it is done", name)
	}
	if fs.Console {
		return s.w.console, nil
	}
	s.w.console, err = start("/tmp", `printf ' \033[38;5;209m✻\033[0m Claude Code (demo)\n\n   /help for help, /model to change the model, /compact to sum up\n\n > '; exec cat`)
	fs.Console = err == nil
	return s.w.console, err
}

// GiveBack implements target.Handover.
func (s *sessions) GiveBack(_ context.Context, name string) error {
	return s.hand(name, session.CanHandOver)
}

func (s *sessions) hand(name, to string) error {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	fs, err := s.get(name)
	if err != nil {
		return err
	}
	fs.Handover, fs.Owner = to, ownerOf(to)
	return nil
}

func ownerOf(handover string) string {
	if handover == session.HandedOver {
		return session.InShalom
	}
	return session.InDesktop
}

func (s *sessions) Archive(_ context.Context, name string) (string, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	fs, err := s.get(name)
	if err != nil {
		return "", err
	}
	if s.a.a.Metadata.Name != local.Name {
		return "", target.ErrArchiveHere
	}
	if fs.State == "running" || fs.State == "needs-you" {
		return "", fmt.Errorf("%s is still at work. Archive it when it is done", name)
	}
	if s.a.archived == nil {
		s.a.archived = map[string]bool{}
	}
	s.a.archived[name] = true
	return "id of " + name, nil
}

func (s *sessions) Unarchive(_ context.Context, id string) error {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	delete(s.a.archived, strings.TrimPrefix(id, "id of "))
	return nil
}

func (s *sessions) Start(_ context.Context, req session.StartRequest) (session.Session, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	name := req.Name
	if name == "" {
		name = fmt.Sprintf("s%d", len(s.a.sessions)+1)
	}
	if _, ok := s.a.sessions[name]; ok {
		return session.Session{}, fmt.Errorf("session %s already exists", name)
	}
	in, err := s.a.work.Find(req.Workspace)
	if err != nil && s.Starts() { // any folder of the computer
		in, err = path.Base(req.Workspace), nil
	}
	if err != nil {
		return session.Session{}, err
	}
	fs := s.a.addSession(name, req.Prompt, "idle", nil, "", "", 1)
	fs.Workspace = in
	fs.lines = []string{banner(s.a.a.Spec.Program.Kind)}
	if s.a.a.Metadata.Name == local.Name {
		fs.Asks = session.AsksNever
		fs.Remote = session.RemoteOff
	}
	if req.Prompt != "" {
		fs.send(req.Prompt)
	}
	return fs.Session, nil
}

func (fs *fsession) send(text string) {
	fs.lines = append(fs.lines, "> "+text)
	fs.queue, fs.then, fs.ask = script(text)
	fs.State, fs.Ask, fs.every = "running", "", 2
}

func (s *sessions) Stop(_ context.Context, name string) error {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	fs, err := s.get(name)
	if err != nil {
		return err
	}
	if s.Starts() { // as on the real computer
		if fs.Owner == session.InDesktop {
			return fmt.Errorf("%s is open in Claude: stop it there", name)
		}
		fs.State, fs.Ask, fs.queue, fs.then = "idle", "", nil, ""
		return nil
	}
	delete(s.a.sessions, name)
	return nil
}

func (s *sessions) get(name string) (*fsession, error) {
	fs, ok := s.a.sessions[name]
	if !ok {
		return nil, fmt.Errorf("no session %q on %s", name, s.a.a.Metadata.Name)
	}
	return fs, nil
}

func (s *sessions) Send(_ context.Context, name, text string) error {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	fs, err := s.get(name)
	if err != nil {
		return err
	}
	fs.send(text)
	return nil
}

// Aside implements target.Aside.
func (s *sessions) Aside(_ context.Context, name, _ string) (string, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	fs, err := s.get(name)
	if err != nil {
		return "", err
	}
	return "Most of it is done. I still have to run the tests, and nothing is blocking me. (" + fs.Name + ")", nil
}

// Rename implements target.Renamer.
func (s *sessions) Rename(_ context.Context, name, to string) (string, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	fs, err := s.get(name)
	if err != nil {
		return "", err
	}
	delete(s.a.sessions, name)
	fs.Name, s.a.sessions[to] = to, fs
	return to, nil
}

// SendLater implements target.Later.
func (s *sessions) SendLater(ctx context.Context, name, text string) error {
	s.w.mu.Lock()
	fs, err := s.get(name)
	if err == nil && fs.State == "running" {
		fs.later = append(fs.later, text)
		s.w.mu.Unlock()
		return nil
	}
	s.w.mu.Unlock()
	return s.Send(ctx, name, text)
}

// SendNow implements target.Later.
func (s *sessions) SendNow(ctx context.Context, name, text string) error {
	s.w.mu.Lock()
	fs, err := s.get(name)
	if err == nil {
		fs.later = slices.DeleteFunc(fs.later, func(t string) bool { return t == text })
	}
	s.w.mu.Unlock()
	return s.Send(ctx, name, text)
}

func (s *sessions) Output(_ context.Context, name string, lines int) (session.Output, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	fs, err := s.get(name)
	if err != nil {
		return session.Output{}, err
	}
	l := fs.lines
	if lines > 0 && len(l) > lines {
		l = l[len(l)-lines:]
	}
	return session.Output{Lines: append([]string(nil), l...)}, nil
}

// Chat is what was said before plus what the screen says. "wake-words" keeps no record, to show the
// terminal fallback.
func (s *sessions) Chat(_ context.Context, name string) (session.Chat, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	fs, err := s.get(name)
	if err != nil {
		return session.Chat{}, err
	}
	if name == "wake-words" {
		return session.Chat{Messages: []session.Message{}}, nil
	}
	var sent []session.Sent
	for _, t := range fs.later {
		sent = append(sent, session.Sent{Text: t, Later: true})
	}
	return session.Chat{Available: true, Sent: sent, Messages: basefake.Number(append(append([]session.Message{}, fs.said...), basefake.Conversation(fs.lines)...))}, nil
}

// Open opens nothing: the demo has no Claude.
func (s *sessions) Open(_ context.Context, name string) error {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	_, err := s.get(name)
	return err
}

func (s *sessions) Allow(_ context.Context, name, message string, alike bool) ([]string, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	fs, err := s.get(name)
	if err != nil {
		return nil, err
	}
	for i := range fs.said {
		if b := fs.said[i].Blocked; b != nil && fmt.Sprintf("m%d", i+1) == message {
			now := *b
			now.Allowed = true
			fs.said[i].Blocked = &now
			if alike {
				return b.Alike, nil
			}
			return b.Only, nil
		}
	}
	return nil, errors.New("that is no longer in the conversation")
}

func (s *sessions) Handled(_ context.Context, name string) error {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	fs, err := s.get(name)
	if err == nil {
		fs.Waiting = ""
	}
	return err
}

func (s *sessions) Answer(_ context.Context, name string, approve bool) error {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	fs, err := s.get(name)
	if err != nil {
		return err
	}
	if fs.State != "needs-you" {
		return fmt.Errorf("%s isn't asking anything", name)
	}
	fs.Ask, fs.State, fs.every = "", "running", 2
	if approve {
		fs.lines = append(fs.lines, "y")
		fs.queue, fs.then = []string{"✓ Approved.", "● Merging…", "✓ Merged into main."}, "done"
	} else {
		fs.lines = append(fs.lines, "n")
		fs.queue, fs.then = []string{"✗ Not now. Waiting for your next message."}, "idle"
	}
	return nil
}

func (s *sessions) Workspaces(context.Context) ([]session.Workspace, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	return s.a.work.List(), nil
}

func (s *sessions) AddWorkspace(_ context.Context, req session.WorkspaceRequest) (session.Workspace, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	return s.a.work.Add(req)
}

func (s *sessions) Models(context.Context) ([]session.Model, error) {
	return basefake.SampleModels, nil
}

func (s *sessions) SetModel(_ context.Context, name string, pick session.ModelPick) error {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	fs, err := s.get(name)
	if err != nil {
		return err
	}
	for _, m := range basefake.SampleModels {
		if m.ID == pick.Model {
			fs.Model = m.Name
			if pick.Effort != "" {
				fs.Model += " (" + pick.Effort + ")"
			}
		}
	}
	return nil
}

// SetAsks is for Claude's sessions on this computer, as with the real one.
func (s *sessions) SetAsks(_ context.Context, name, asks string) error {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	fs, err := s.get(name)
	if err == nil {
		fs.Asks = asks
	}
	return err
}

// SetRemote is for the same ones.
func (s *sessions) SetRemote(_ context.Context, name string, on bool) error {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	fs, err := s.get(name)
	if err == nil {
		if fs.Remote = session.RemoteOff; on {
			fs.Remote = session.RemoteOn
		}
	}
	return err
}

func (s *sessions) Panes(context.Context) ([]session.Pane, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	var out []session.Pane
	for _, fs := range s.a.sortedSessions() {
		p := session.Pane{Name: fs.Name, State: fs.State, Title: fs.Title, Message: fs.Ask}
		if len(fs.lines) > 0 && p.Message == "" {
			p.Message = fs.lines[len(fs.lines)-1]
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *sessions) Close() error { return nil }

const demoPlan = "---\ntitle: Checkout plan\nowner: storefront\n---\n# Checkout plan\n\nThe form **loses the address** when a card is declined. This is how we fix it, see [the ticket](https://example.com/42).\n\n## Steps\n\n1. Keep the address in the session\n   - also when the tab closes\n   - for `30 min`, then forget it\n2. Show what went wrong next to the field\n\n   ```go\n   if err := pay(ctx, card); err != nil {\n   \treturn keep(address)\n   }\n   ```\n3. Test with a declined card\n\n## Libraries\n\n| Library | Size | Keeps the form? |\n|:--|--:|:-:|\n| One | 12 KB | yes |\n| Two, with `a|b` | 48 KB | no |\n\n### To do\n\n- [x] Compare the two\n- [ ] Pick one\n\n> Decide before Friday.\n>\n> - The sale starts then\n\n---\n\nLast changed by the agent.\n"
