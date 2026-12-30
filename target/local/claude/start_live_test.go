package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// TestStartForReal starts a session, forks it, and sees the fork's report come back to it.
func TestStartForReal(t *testing.T) {
	if os.Getenv("LOCAL_START") == "" {
		t.Skip("LOCAL_START=1 starts two throwaway Claude sessions (haiku)")
	}
	dir := here.Real(t.TempDir())
	cl := newClaude()
	cl.temp, cl.desktop, cl.done = nil, filepath.Join(dir, "none"), filepath.Join(dir, "handled.json")
	c := &client{c: cl}
	is := func(name string) (s session.Session) {
		all, err := c.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range all {
			if x.Name == name {
				s = x
			}
		}
		return s
	}
	rests := func(name string) {
		t.Helper()
		for end := time.Now().Add(80 * time.Second); is(name).State == "running" || is(name).State == ""; time.Sleep(500 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s: %+v", name, is(name))
			}
		}
	}
	s, err := c.Start(t.Context(), session.StartRequest{Name: "Throwaway start test", Workspace: dir, Prompt: "My code word is pomegranate. Reply only: ok", Pick: &session.ModelPick{Model: "haiku"}})
	if err != nil {
		t.Fatal(err)
	}
	id := cl.forks()[0].Claude
	t.Cleanup(func() {
		if f := transcript(cl.home, id); f != "" {
			_ = os.RemoveAll(filepath.Dir(f)) // that folder's only
		}
	})
	if x := is(s.Name); x.State != "running" || x.Owner != session.InShalom {
		t.Errorf("at the start: %+v", x)
	}
	rests(s.Name)
	name, err := c.Fork(t.Context(), id, "Throwaway fork", "Say the code word and nothing else.")
	if err != nil {
		t.Fatal(err)
	}
	if x := is(name); x.Parent != s.Name || x.State != "running" {
		t.Errorf("the fork: %+v", x)
	}
	rests(name)
	for end := time.Now().Add(60 * time.Second); ; time.Sleep(500 * time.Millisecond) {
		chat, err := cl.talk.read(transcript(cl.home, id))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range chat.Messages {
			if m.Role == "you" && strings.Contains(m.Text, "not from the user") && strings.Contains(strings.ToLower(m.Text), "pomegranate") {
				t.Log(m.Text)
				rests(s.Name)
				return
			}
		}
		if time.Now().After(end) {
			t.Fatalf("no report: %+v", chat.Messages)
		}
	}
}
