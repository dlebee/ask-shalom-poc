package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
)

func TestReadWorkspaces(t *testing.T) {
	ws := readWorkspaces("/w", strings.Join([]string{
		"zeta\t\thttps://user:secret@example.com/zeta.git\t",
		"home\t\t\t", "libs/zeta\t\t\t", "Alpha\tfailed\thttps://example.com/a\tfatal: no \x1b such repo",
		"../out\t\t\t", "/abs\t\t\t", "a b\t\t\t", ".git\t\t\t", "zeta\t\ttwice\t", "junk"}, "\n"))
	var got []string
	for _, w := range ws {
		got = append(got, w.Name+"="+w.Path)
	}
	if s := strings.Join(got, " "); s != "home=/w Alpha=/w/Alpha home-2=/w/home libs-zeta=/w/libs/zeta zeta=/w/zeta" {
		t.Errorf("%s", s)
	}
	if ws[4].Repo != "https://example.com/zeta.git" || ws[1].State != session.WorkspaceFailed || ws[1].Message != "fatal: no such repo" {
		t.Errorf("%+v", ws)
	}
}

func TestWorkspaceNames(t *testing.T) {
	for s, ok := range map[string]bool{"kevaso": true, "my.app_2": true, "": false, "home": false, "Home": false, "..": false, "a..b": false, "a/b": false, "/a": false, ".git": false, "-x": false, "a b": false, "a;b": false, "a\nb": false, strings.Repeat("a", 65): false} {
		if workspaceName(s) != ok {
			t.Errorf("%q", s)
		}
	}
}

// Workspaces for real, with tmux and git, where the service owns the tmux server (Kevaso) and where it
// only reaches it (Kubernetes).
func TestWorkspaces(t *testing.T) {
	for _, x := range []string{"tmux", "git", "jq", "ps"} {
		if _, err := exec.LookPath(x); err != nil {
			t.Skip("no " + x + " here")
		}
	}
	for _, own := range []bool{true, false} {
		t.Run(map[bool]string{true: "own", false: "sidecar"}[own], func(t *testing.T) { tryWorkspaces(t, own) })
	}
}

func tryWorkspaces(t *testing.T, own bool) {
	ctx, home := t.Context(), t.TempDir()
	t.Setenv("HOME", home)
	sh := func(script string) string {
		t.Helper()
		out, err := exec.Command("sh", "-c", script).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", script, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	// git reads https://repos.test from a folder; slow.test answers nothing for a while.
	sh(`cd "$HOME" && mkdir -p src work && git config --global user.email a@b.c && git config --global user.name x
git init -q -b main src/app && cd src/app && echo hi >README && git add . && git commit -qm one && git branch side
git config --global url."file://$HOME/src/".insteadOf https://repos.test/
git config --global url."ext::sh -c sleep% 60;% #".insteadOf https://slow.test/ && git config --global protocol.ext.allow always
mkdir -p "$HOME/work/libs" && git clone -q "$HOME/src/app" "$HOME/work/libs/deep" && mkdir "$HOME/work/plain"`)
	tm := Tmux{Socket: filepath.Join(home, "s")}
	work := filepath.Join(home, "work")
	start := func() *Service {
		if err := tm.EnsureServer(ctx); err != nil {
			t.Fatal(err)
		}
		spec := v1.AgentSpec{Workspace: &v1.Workspace{Repos: []v1.Repo{{URL: "https://repos.test/app", Path: "libs/deep"}}}}
		s, err := New(Config{Spec: spec, Program: echoer{resumable: true}, Tmux: tm, OwnServer: own, Workdir: work, Poll: 100 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := start()
	defer func() { exec.Command("tmux", "-S", tm.Socket, "kill-server").Run() }()
	list := func() string {
		t.Helper()
		ws, err := s.Workspaces(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, w := range ws {
			out = append(out, strings.TrimSuffix(w.Name+":"+w.State, ":"))
		}
		return strings.Join(out, " ")
	}
	if got := list(); got != "home deep" { // a folder nobody added is only a folder
		t.Fatal(got)
	}

	w, err := s.AddWorkspace(ctx, session.WorkspaceRequest{Repo: "https://repos.test/app", Branch: "side"})
	if err != nil || w.Name != "app" || w.State != "" || w.Path != work+"/app" || w.Repo != "https://repos.test/app" {
		t.Fatalf("%+v %v", w, err)
	}
	if b := sh("git -C " + w.Path + " branch --show-current"); b != "side" {
		t.Error(b)
	}
	if _, err := s.AddWorkspace(ctx, session.WorkspaceRequest{Repo: "https://repos.test/app"}); !errors.Is(err, ErrWorkspaceExists) {
		t.Errorf("again: %v", err)
	}
	if w, err := s.AddWorkspace(ctx, session.WorkspaceRequest{Name: "notes"}); err != nil || w.State != "" || w.Repo != "" {
		t.Errorf("%+v %v", w, err)
	}
	for _, r := range []session.WorkspaceRequest{{}, {Name: "../x"}, {Name: "home"}, {Name: "x", Repo: "git@github.com:a/b"}, {Name: "x", Repo: "https://u:p@repos.test/app"}, {Name: "x", Repo: "https://repos.test/app", Branch: "-u"}} {
		if _, err := s.AddWorkspace(ctx, r); !errors.Is(err, ErrBadWorkspace) {
			t.Errorf("%+v: %v", r, err)
		}
	}
	sh(`mkdir "$HOME/work/full" && echo x >"$HOME/work/full/x"`)
	if _, err := s.AddWorkspace(ctx, session.WorkspaceRequest{Name: "full", Repo: "https://repos.test/app"}); err == nil || !strings.Contains(err.Error(), "files in it") {
		t.Errorf("%v", err)
	}

	// A clone that fails says why, and its name can be used again.
	w, err = s.AddWorkspace(ctx, session.WorkspaceRequest{Name: "lib", Repo: "https://repos.test/none"})
	if err != nil || w.State != session.WorkspaceFailed || !strings.Contains(w.Message, "fatal:") {
		t.Errorf("%+v %v", w, err)
	}
	if _, err := s.Start(ctx, session.StartRequest{Name: "x", Workspace: "lib"}); err == nil || !strings.Contains(err.Error(), "could not be cloned") {
		t.Errorf("%v", err)
	}
	if w, err := s.AddWorkspace(ctx, session.WorkspaceRequest{Name: "lib", Repo: "https://repos.test/app"}); err != nil || w.State != "" {
		t.Errorf("%+v %v", w, err)
	}

	// A slow one doesn't hold anyone up, and is seen.
	at := time.Now()
	w, err = s.AddWorkspace(ctx, session.WorkspaceRequest{Name: "slow", Repo: "https://slow.test/x"})
	if err != nil || w.State != session.WorkspaceCloning || time.Since(at) > 5*time.Second {
		t.Errorf("%+v %v after %v", w, err, time.Since(at))
	}
	if got := list(); got != "home app deep lib notes slow:cloning" {
		t.Error(got)
	}

	// Sessions in them, and still there after a restart.
	where := func(name, want, workspace string) {
		t.Helper()
		x, err := s.Get(ctx, name)
		if err != nil || x.Workspace != workspace {
			t.Fatalf("%+v %v", x, err)
		}
		if got := sh("tmux -S " + tm.Socket + " display-message -p -t =" + name + ": '#{pane_current_path}'"); got != want {
			t.Errorf("%s is in %s", name, got)
		}
	}
	for _, r := range []session.StartRequest{{Name: "one", Workspace: "App"}, {Name: "two"}, {Name: "three", Workspace: "deep"}} {
		if _, err := s.Start(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Start(ctx, session.StartRequest{Name: "x", Workspace: "none"}); !errors.Is(err, ErrNoWorkspace) {
		t.Errorf("%v", err)
	}
	time.Sleep(300 * time.Millisecond)
	check := func() {
		t.Helper()
		where("one", work+"/app", "app")
		where("two", work, "")
		where("three", work+"/libs/deep", "deep")
	}
	check()
	if got := sh(`jq -r '.projects | keys[]' "$HOME/.claude.json"`); got != work+"/app\n"+work+"/libs/deep" {
		t.Errorf("trusted: %s", got)
	}
	keep := func(until string) {
		t.Helper()
		c, stop := context.WithCancel(ctx)
		defer stop()
		ready := make(chan struct{})
		go KeepSessions(c, tm, echoer{resumable: true}, v1.ProgramSpec{}, work, ready)
		<-ready
		for range 60 {
			if b, _ := os.ReadFile(filepath.Join(home, session.SessionsFile)); strings.Contains(string(b), until) {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("the sessions were not written down")
	}
	keep(`"dir": "` + work + `/libs/deep"`)
	sh("tmux -S " + tm.Socket + " kill-server; pkill -f '[a]sk-shalom-clone|[s]low.test|[r]emote-ext'; true")
	s = start()
	keep(`"three"`)
	time.Sleep(300 * time.Millisecond)
	check()
	ws, _ := s.Workspaces(ctx)
	if l := ws[len(ws)-1]; l.Name != "slow" || l.State != session.WorkspaceFailed || !strings.Contains(l.Message, "interrupted") {
		t.Errorf("%+v", l)
	}
}
