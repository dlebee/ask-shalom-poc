package backend_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/app/internal/fake"
	"github.com/dlebee/ask-shalom-poc/target"
	"github.com/dlebee/ask-shalom-poc/target/local"
)

func TestComputer(t *testing.T) {
	w := fake.Wiring(true)
	b, err := backend.New(w, filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second changes nothing
		if s, err := b.AddComputer(); err != nil || len(s.Targets) != 1 || s.Targets[0] != local.Ref() {
			t.Fatalf("%v %+v", err, s.Targets)
		}
	}
	a := b.Agents()
	if len(a) != 1 || !a[0].Computer || a[0].Sessions[0].Workspace == "" {
		t.Fatalf("%+v", a)
	}
	p := backend.PaneRef{Target: local.Name, Namespace: local.Namespace, Agent: local.Name}
	for _, c := range b.Overview(p).Sessions {
		if c.Said != "" || len(c.Lines) > 0 || c.Error != "" || c.Workspace == "" {
			t.Fatalf("the list read what was said: %+v", c)
		}
	}
	if _, err := b.SendToAgent(p, "hi"); err == nil {
		t.Fatal("picked one of the owner's sessions by itself")
	}

	b.Watch(t.Context())
	time.Sleep(300 * time.Millisecond)
	p.Session = "Checkout bug"
	news := func() (out []string) {
		for _, e := range b.Chat() {
			out = append(out, e.Text)
		}
		return out
	}
	wait := func(d time.Duration, ok func() bool) bool {
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if ok() {
				return true
			}
		}
		return false
	}
	state := func(want string) func() bool {
		return func() bool {
			for _, s := range b.Agents()[0].Sessions {
				if s.Name == p.Session {
					return s.State == want
				}
			}
			return false
		}
	}
	// The owner works in Claude itself: no news of it.
	tg, err := w.Open(t.Context(), local.Ref())
	if err != nil {
		t.Fatal(err)
	}
	own, err := tg.Sessions(t.Context(), target.AgentRef{Namespace: p.Namespace, Name: p.Agent})
	if err != nil {
		t.Fatal(err)
	}
	if err := own.Send(t.Context(), p.Session, "look at it"); err != nil {
		t.Fatal(err)
	}
	if !wait(5*time.Second, state("running")) || !wait(10*time.Second, state("idle")) {
		t.Fatal("the fake never finished")
	}
	if wait(3*time.Second, func() bool { return len(news()) > 0 }) {
		t.Fatalf("told about the owner's own work: %q", news())
	}
	// Through Ask Shalom: its answer is news.
	if err := b.SendDirect(p, "look at it"); err != nil {
		t.Fatal(err)
	}
	if !wait(20*time.Second, func() bool { return len(news()) > 0 }) {
		t.Fatal("no word of the answer")
	}
	if n := news(); len(n) != 1 || strings.Contains(n[0], "wrong") {
		t.Fatalf("%q", n)
	}
}

// ChatGPT stands next to Claude on this computer. Sessions of both can be started here. One that is open in Claude can't be stopped from here.
func TestShowProgram(t *testing.T) {
	if err := local.Missing("codex"); err != nil {
		t.Skip(err)
	}
	b, err := backend.New(fake.Wiring(true), filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if s, err := b.ShowProgram("codex", true); err != nil || len(s.Targets) != 1 || s.Targets[0].Context != "codex" {
		t.Fatal(s.Targets, err)
	}
	if s, err := b.AddComputer(); err != nil || len(s.Targets) != 1 || s.Targets[0].Context != "claude,codex" {
		t.Fatal(s.Targets, err)
	}
	a := b.Agents()
	if len(a) != 2 || a[0].Name != "chatgpt" || !a[0].Computer || !a[0].Starts || !a[1].Starts {
		t.Fatalf("%+v", a)
	}
	p := backend.PaneRef{Target: local.Name, Namespace: local.Namespace, Agent: "chatgpt", Session: "Price list import"}
	if err := b.StopSession(p); err != nil {
		t.Error(err)
	}
	p.Agent, p.Session = local.Name, "Checkout bug"
	if err := b.StopSession(p); err == nil {
		t.Error("stopped one that is open in Claude")
	}
	if s, err := b.ShowProgram("codex", false); err != nil || s.Targets[0] != local.Ref() {
		t.Error(s.Targets, err)
	}
	if _, err := b.AddComputer(); err != nil || len(b.Agents()) != 1 {
		t.Error("ChatGPT is still there")
	}
}
