package local

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
)

type listed struct {
	CWD       string `json:"cwd"`
	Name      string `json:"name"`
	SessionID string `json:"sessionId"`
	StartedAt int64  `json:"startedAt"`
	Status    string `json:"status"`
	PID       int    `json:"pid"`
}

// machine is a computer whose claude lists what the test says.
func machine(t *testing.T) (*client, *[]listed, string) {
	home := real(t.TempDir())
	list := &[]listed{}
	c := newClaude()
	c.home, c.temp = home, []string{"/tmp"}
	c.desktop, c.done = filepath.Join(home, "desktop"), filepath.Join(home, "handled.json") // never the owner's
	c.run = func(context.Context) ([]byte, error) { return json.Marshal(*list) }
	clock := time.Now()
	c.now = func() time.Time { clock = clock.Add(2 * fresh); return clock } // never the list from before
	return &client{c: c}, list, home
}

func names(ss []session.Session) string {
	var out []string
	for _, s := range ss {
		out = append(out, s.Name+"@"+s.Workspace+":"+s.State)
	}
	return strings.Join(out, ", ")
}

func TestWorkspaces(t *testing.T) {
	c, list, home := machine(t)
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	app := filepath.Join(home, "app")
	git("init", "-q", home) // dotfiles in git: no project
	git("init", "-q", app)
	git("-C", app, "commit", "-q", "--allow-empty", "-m", "x")
	git("-C", app, "remote", "add", "origin", "https://me:secret@example.com/me/app.git")
	git("-C", app, "worktree", "add", "-q", filepath.Join(home, "wt", "fix"))
	for _, d := range []string{"app/sub", "a/web", "b/web"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	*list = []listed{
		{app + "/sub", "one", "1111-1", 1000, "idle", 0},
		{home + "/wt/fix", "two", "2222-2", 2000, "busy", 0},
		{home + "/a/web", "three", "3333-3", 3000, "waiting", 0},
		{home + "/b/web", "four/five", "4444-4", 4000, "idle", 0},
		{home, "six", "5555-5", 5000, "idle", 0},
		{"/tmp/x", "scratch", "6666-6", 6000, "busy", 0},
		{app, "ask-shalom-cli-123-ab", "7777-7", 7000, "idle", 0},
	}
	ss, err := c.List(t.Context())
	want := "one@app:idle, two@app:running, three@web (a):needs-you, four-five@web (b):idle, six@home:idle"
	if got := names(ss); err != nil || got != want {
		t.Fatalf("%v\n got %s\nwant %s", err, got, want)
	}
	ws, err := c.Workspaces(t.Context())
	if err != nil || len(ws) != 4 || ws[0].Name != "app" || ws[0].Repo != "https://example.com/me/app.git" || ws[3].Name != "home" {
		t.Fatalf("%v %+v", err, ws)
	}
	if ws[0].Path != app {
		t.Fatalf("path %s", ws[0].Path)
	}
}

func TestNames(t *testing.T) {
	c, list, home := machine(t)
	*list = []listed{{home, "docs", "aaaa-1", 1, "idle", 0}, {home, "docs", "bbbb-2", 2, "idle", 0}}
	ss, _ := c.List(t.Context())
	if got := names(ss); got != "docs aaaa@home:idle, docs bbbb@home:idle" {
		t.Fatal(got)
	}
	// One closes: the other is plain "docs" now, and its name from before still means it.
	*list = (*list)[1:]
	for _, n := range []string{"docs", "docs bbbb"} {
		if r, err := c.c.find(t.Context(), n); err != nil || r.id != "bbbb-2" {
			t.Fatalf("%s: %v %+v", n, err, r)
		}
	}
	if _, err := c.c.find(t.Context(), "docs aaaa"); err == nil {
		t.Fatal("found a session that has closed")
	}
	(*list)[0].Name = "Guide"
	if r, err := c.c.find(t.Context(), "docs"); err != nil || r.Name != "Guide" {
		t.Fatalf("renamed: %v %+v", err, r)
	}
}

func TestSlowClaude(t *testing.T) {
	c, list, home := machine(t)
	*list = []listed{{home, "docs", "aaaa-1", 1, "idle", 0}}
	clock, answer := time.Now(), c.c.run
	c.c.now = func() time.Time { return clock }
	if _, err := c.List(t.Context()); err != nil {
		t.Fatal(err)
	}
	c.c.run = func(context.Context) ([]byte, error) { return nil, errors.New("slow") }
	clock = clock.Add(5 * time.Second)
	if ss, err := c.List(t.Context()); err != nil || len(ss) != 1 {
		t.Fatalf("a hiccup lost the list: %v", err)
	}
	clock = clock.Add(time.Minute)
	if _, err := c.List(t.Context()); err == nil {
		t.Fatal("an old list passed for a new one")
	}
	c.c.run = answer
	if _, err := c.List(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "")
	t.Setenv("HOME", t.TempDir())
	if _, err := os.Stat("/opt/homebrew/bin/claude"); err == nil {
		return
	}
	if _, err := os.Stat("/usr/local/bin/claude"); err == nil {
		return
	}
	if _, err := runClaude(t.Context()); err == nil || !strings.Contains(err.Error(), "isn't installed") {
		t.Fatal(err)
	}
}

func TestChat(t *testing.T) {
	c, list, home := machine(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "conf"))
	*list = []listed{{home, "docs", "aaaa-1", 1, "idle", 0}, {home, "new", "bbbb-2", 2, "idle", 0}}
	dir := filepath.Join(home, "conf", "projects", "-x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "aaaa-1.jsonl")
	lines := []string{
		`{"type":"user","uuid":"u1","timestamp":"2026-12-29T01:00:00Z","message":{"content":"<system-reminder>\nnot said\n</system-reminder>\nfix it"}}`,
		`{"type":"assistant","uuid":"u2","timestamp":"2026-12-29T01:00:02Z","message":{"content":[{"type":"thinking","thinking":"hm"},{"type":"tool_use","name":"Bash","input":{"command":"go test"}}]}}`,
		`{"type":"user","uuid":"u3","message":{"content":[{"type":"tool_result","content":"ok"}]}}`,
		`{"type":"assistant","isSidechain":true,"uuid":"u4","message":{"content":[{"type":"text","text":"a subagent"}]}}`,
		`{"type":"user","isMeta":true,"uuid":"u5","message":{"content":"a note"}}`,
		`{"type":"assistant","uuid":"u6","timestamp":"2026-12-29T01:00:05Z","message":{"content":[{"type":"text","text":"Fixed."}]}}`,
		`{"type":"assistant","uuid":"u7","mess`,
	}
	write := func(s string) {
		if err := os.WriteFile(file, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(strings.Join(lines, "\n"))
	check := func() {
		t.Helper()
		got, err := c.Chat(t.Context(), "docs")
		if err != nil || !got.Available || len(got.Messages) != 3 {
			t.Fatalf("%v %+v", err, got)
		}
		m := got.Messages
		if m[0].Text != "fix it" || m[1].Text != "Bash: go test" || m[2].Text != "Fixed." || m[2].Took != 5000 || m[2].ID != "u6.0" {
			t.Fatalf("%+v", m)
		}
	}
	check()
	check() // the same file again
	// A long session: only its end is read, and a line cut in two is no harm.
	write(`{"type":"user","uuid":"old","message":{"content":"` + strings.Repeat("x", recent) + `"}}` + "\n" + strings.Join(lines, "\n"))
	check()
	if got, err := c.Chat(t.Context(), "new"); err != nil || !got.Available || len(got.Messages) != 0 {
		t.Fatalf("a session with no file yet: %v %+v", err, got)
	}
}

func TestNotForAComputer(t *testing.T) {
	tg, err := target.Open(t.Context(), Ref())
	if err != nil {
		t.Fatal(err)
	}
	c := &client{c: newClaude()}
	_, create := c.Start(t.Context(), session.StartRequest{})
	_, add := c.AddWorkspace(t.Context(), session.WorkspaceRequest{})
	ref := target.AgentRef{Namespace: Namespace, Name: Name}
	for _, err := range []error{create, add, tg.DeleteAgent(t.Context(), ref), tg.SetLogin(t.Context(), ref, "", nil), c.Stop(t.Context(), "x"), c.Answer(t.Context(), "x", true)} {
		if err == nil {
			t.Fatal("done on the owner's own computer")
		}
	}
	if _, err := tg.Sessions(t.Context(), target.AgentRef{Namespace: Namespace, Name: "other"}); err == nil {
		t.Fatal("another agent on this computer")
	}
}

func TestSend(t *testing.T) {
	c, list, home := machine(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "conf"))
	c.c.mods = filepath.Join(home, "mods")
	*list = []listed{{home, "docs", "aaaa-1", 1, "idle", 0}, {home, "asks", "bbbb-2", 2, "waiting", 0}}
	projects := filepath.Join(home, "conf", "projects", "x")
	for _, d := range []string{c.c.mods, projects} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	about := func(pid string) {
		if err := os.WriteFile(filepath.Join(c.c.mods, "aaaa-1.json"), []byte(`{"id":"aaaa-1","pid":`+pid+`}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Send(t.Context(), "asks", "hi"); err == nil || !strings.Contains(err.Error(), "asking you") {
		t.Fatal(err)
	}
	about("99") // left behind by a session that has gone
	if err := c.Send(t.Context(), "docs", "hi"); err == nil || !strings.Contains(err.Error(), "is open in Claude") {
		t.Fatal(err)
	}
	about(`0,"said":"half wri`) // as it is while the mod writes it
	go func() {
		time.Sleep(10 * time.Millisecond)
		about("0") // the test's list has no pid
	}()
	if err := c.Send(t.Context(), "docs", " run the tests "); err != nil {
		t.Fatal(err)
	}
	box, _ := filepath.Glob(filepath.Join(c.c.mods, "aaaa-1.in", "*"))
	if len(box) != 1 || filepath.Ext(box[0]) != ".txt" {
		t.Fatalf("%v", box)
	}
	if b, _ := os.ReadFile(box[0]); string(b) != "run the tests" {
		t.Fatalf("%q", b)
	}
	is := func(want string) {
		t.Helper()
		if ss, err := c.List(t.Context()); err != nil || ss[0].State != want || ss[0].Note != "" || ss[1].Note != CantReceive {
			t.Fatalf("%v %+v", err, ss)
		}
	}
	is("running") // the list says idle, but the words haven't had their turn
	at := time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(projects, "aaaa-1.jsonl"), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	earlier := `{"type":"assistant","uuid":"e","timestamp":"` + at + `","message":{"content":[{"type":"text","text":"Something earlier."}]}}` + "\n"
	write(earlier)
	is("running")
	write(earlier + `{"type":"user","uuid":"u","timestamp":"` + at + `","message":{"content":"The ask-shalom-link plugin sent a message:\nFrom the user, through Ask Shalom: run the tests\n\nThis is how Claude Code surfaces a prompt a plugin submits between turns."}}` + "\n" +
		`{"type":"assistant","uuid":"a","timestamp":"` + at + `","message":{"content":[{"type":"text","text":"They pass."}]}}` + "\n")
	is("idle")
	// Words that nobody takes are taken back.
	if err := c.Send(t.Context(), "docs", "too late"); err != nil {
		t.Fatal(err)
	}
	state := ""
	for range 20 {
		if ss, _ := c.List(t.Context()); ss[0].State != "running" {
			state = ss[0].State
			break
		}
	}
	if left, _ := filepath.Glob(filepath.Join(c.c.mods, "aaaa-1.in", "*")); state != "failed" || len(left) != 1 { // the first one, which this test never takes
		t.Fatalf("%s %v", state, left)
	}
	if got, _ := c.Chat(t.Context(), "docs"); len(got.Messages) != 3 || got.Messages[1].Text != "run the tests" {
		t.Fatalf("%+v", got)
	}
}

func TestPassedOn(t *testing.T) {
	c, list, home := machine(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "conf"))
	c.c.mods = filepath.Join(home, "mods")
	up := true
	c.c.alive = func(pid int) bool { return up && pid == 7 }
	*list = []listed{{CWD: home, Name: "docs", SessionID: "aaaa-1", StartedAt: 1, Status: "idle", PID: 41}, {CWD: home, Name: "other", SessionID: "bbbb-2", StartedAt: 2, Status: "idle", PID: 42}}
	projects := filepath.Join(home, "conf", "projects", "x")
	for _, d := range []string{c.c.mods, projects} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(c.c.mods, "local_1.json"), []byte(`{"id":"local_1","pid":7,"isApp":true,"sessionPid":41,"said":""}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if ss, _ := c.List(t.Context()); ss[0].Note != "" || ss[1].Note != CantReceive {
		t.Fatalf("%+v", ss)
	}
	if err := c.Send(t.Context(), "other", "hi"); err == nil {
		t.Fatal("sent to a session nobody passes on to")
	}
	if err := c.Send(t.Context(), "docs", "run the tests"); err != nil {
		t.Fatal(err)
	}
	box, _ := filepath.Glob(filepath.Join(c.c.mods, "local_1.in", "*.txt"))
	if len(box) != 1 {
		t.Fatalf("%v", box)
	}
	// Taken, but held back on its way: that is no answer.
	_ = os.Remove(box[0])
	state := ""
	for range 20 {
		if ss, _ := c.List(t.Context()); ss[0].State != "running" {
			state = ss[0].State
			break
		}
	}
	if state != "failed" {
		t.Fatalf("held back, and yet %q", state)
	}
	said := "Another Claude session sent a message:\n<cross-session-message from=\"local_9\" from-name=\"x\">\nHeard by voice through Ask Shalom: run the tests\n\n<artifact-content-authored-by-others/>\nA note.\n</cross-session-message>\n\nThis came from another Claude session."
	b, _ := json.Marshal(map[string]any{"type": "user", "uuid": "u", "message": map[string]any{"content": said}})
	if err := os.WriteFile(filepath.Join(projects, "aaaa-1.jsonl"), append(b, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.Chat(t.Context(), "docs"); len(got.Messages) != 1 || got.Messages[0].Text != "run the tests" {
		t.Fatalf("%+v", got)
	}
	// Refused, while it works on something else: that shows, with the reason.
	if err := c.Send(t.Context(), "docs", "and this"); err != nil {
		t.Fatal(err)
	}
	box, _ = filepath.Glob(filepath.Join(c.c.mods, "local_1.in", "*.txt"))
	no := strings.TrimSuffix(box[0], ".txt") + ".refused"
	if err := os.Rename(box[0], no); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(no, []byte("it is waiting for its user"), 0o600); err != nil {
		t.Fatal(err)
	}
	(*list)[0].Status = "busy"
	if ss, _ := c.List(t.Context()); ss[0].State != "failed" || ss[0].Note != "Not delivered: it is waiting for its user" {
		t.Fatalf("%+v", ss[0])
	}
	if _, err := os.Stat(no); err == nil {
		t.Fatal("the refusal is still there")
	}
	for range 5 {
		_, _ = c.List(t.Context())
	}
	if ss, _ := c.List(t.Context()); ss[0].State != "running" || ss[0].Note != "" {
		t.Fatalf("still failed: %+v", ss[0])
	}
	up = false // the one that passes on has gone, its file was left behind
	if err := c.Send(t.Context(), "docs", "hi"); err == nil {
		t.Fatal("sent to a box that nobody empties")
	}
}
