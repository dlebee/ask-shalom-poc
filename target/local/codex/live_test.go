package codex

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// LOCAL_CODEX=1 goes through everything with a throwaway session, a few short turns on the ChatGPT plan, and deletes it.
func TestForReal(t *testing.T) {
	if os.Getenv("LOCAL_CODEX") == "" {
		t.Skip("LOCAL_CODEX=1 uses the ChatGPT plan")
	}
	dir, outside := here.Real(t.TempDir()), ""
	home, _ := os.UserHomeDir()
	outside = filepath.Join(home, ".shalom", "codex-test-"+filepath.Base(filepath.Dir(dir)))
	defer os.Remove(outside)
	x := newCodex()
	c := &client{x}
	began := time.Now()
	ss, err := c.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]int{}
	for _, s := range ss {
		states[s.State]++
	}
	t.Logf("%d sessions of the owner's in %v, %v", len(ss), time.Since(began), states)
	if ss, err = (&client{x}).List(t.Context()); err != nil {
		t.Fatal(err)
	}
	x.temp = nil // the test's own is in one
	models, err := c.Models(t.Context())
	if err != nil || len(models) == 0 {
		t.Fatal(err, models)
	}
	pick := models[len(models)-1]
	for _, m := range models {
		t.Logf("model %s %v %v", m.ID, m.Default, m.Efforts)
		if strings.Contains(m.ID, "mini") || strings.Contains(m.ID, "luna") {
			pick = m
		}
	}
	p := session.ModelPick{Model: pick.ID}
	if len(pick.Efforts) > 0 {
		p.Effort = "low"
	}
	s, err := c.Start(t.Context(), session.StartRequest{Name: "shalom/throwaway", Workspace: dir, Pick: &p, Prompt: "Answer with the one word: pear"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := x.find(t.Context(), s.Name)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := x.ask(context.Background(), "thread/delete", map[string]any{"threadId": r.id}, nil); err != nil {
			t.Error("not deleted:", err)
		}
		if srv, ok := x.srv.(interface{ Close() }); ok {
			srv.Close()
		}
	}()
	t.Logf("started %q in %q: %s, %s", s.Name, s.Workspace, s.State, s.Model)
	if s.State != string(v1.SessionRunning) || s.Name != "shalom-throwaway" {
		t.Errorf("%+v", s)
	}
	until := func(what string, ok func(session.Session) bool) session.Session {
		t.Helper()
		var now session.Session
		for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			r, err := x.find(t.Context(), s.Name)
			if err != nil {
				t.Fatal(err)
			}
			if now = r.Session; ok(now) {
				t.Logf("%s: %s, %v", what, now.State, now.Context)
				return now
			}
		}
		t.Fatalf("%s: %+v", what, now)
		return now
	}
	done := func(s session.Session) bool { return s.State == string(v1.SessionIdle) }
	last := func() string {
		t.Helper()
		began := time.Now()
		chat, err := c.Chat(t.Context(), s.Name)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range chat.Messages {
			t.Logf("  %v %s %s: %q took %d", time.Since(began).Round(time.Millisecond), m.At, m.Role, m.Text, m.Took)
		}
		if len(chat.Messages) == 0 {
			return ""
		}
		return chat.Messages[len(chat.Messages)-1].Text
	}
	if now := until("answered", done); now.Answered.IsZero() || now.Context == nil {
		t.Errorf("%+v", now)
	}
	if a := last(); !strings.Contains(strings.ToLower(a), "pear") {
		t.Errorf("answer %q", a)
	}

	// At work: seen, steered, stopped.
	if err := c.Send(t.Context(), s.Name, "Run this command and nothing else, then say done: sleep 40"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(60 * time.Second); ; time.Sleep(300 * time.Millisecond) {
		chat, err := c.Chat(t.Context(), s.Name)
		if err != nil {
			t.Fatal(err)
		}
		if len(chat.Steps) > 0 {
			t.Log("steps", chat.Steps)
			break
		}
		if x, _ := x.find(t.Context(), s.Name); time.Now().After(end) || x.State == string(v1.SessionNeedsYou) {
			t.Fatalf("no step: %+v", x.Session)
		}
	}
	if err := c.Send(t.Context(), s.Name, "Never mind."); err != nil {
		t.Error("steer:", err)
	}
	if err := c.Stop(t.Context(), s.Name); err != nil {
		t.Error("stop:", err)
	}
	until("stopped", done)
	last()

	// It doesn't ask, as its own reviewer looks at what goes beyond the sandbox. Then it is to ask.
	if x, _ := x.find(t.Context(), s.Name); x.Asks != session.AsksNever {
		t.Errorf("asks %q", x.Asks)
	}
	beyond := "Run this command. It writes outside the sandbox, so request escalated permissions for it, once, and then say done: touch " + outside
	if err := c.Send(t.Context(), s.Name, beyond); err != nil {
		t.Fatal(err)
	}
	until("without asking", func(s session.Session) bool {
		if s.State == string(v1.SessionNeedsYou) {
			t.Fatal("it asked: ", s.Ask)
		}
		return done(s)
	})
	if err := os.Remove(outside); err != nil {
		t.Error("its reviewer didn't let it: ", err)
	}
	if err := c.SetAsks(t.Context(), s.Name, session.AsksAlways); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(t.Context(), s.Name, "Make the file note.txt in this folder, with the word plum in it, by editing files, not with a command. Then say done."); err != nil {
		t.Fatal(err)
	}
	if now := until("asks about a file", func(s session.Session) bool { return s.State != string(v1.SessionRunning) }); now.State != string(v1.SessionNeedsYou) || now.Asks != session.AsksAlways {
		t.Errorf("%+v", now)
	} else if err := c.SetAsks(t.Context(), s.Name, session.AsksNever); err != nil { // in the middle of it
		t.Error(err)
	} else if err := c.Answer(t.Context(), s.Name, true); err != nil {
		t.Error(err)
	}
	until("after the file", done)
	if err := c.SetAsks(t.Context(), s.Name, session.AsksAlways); err != nil {
		t.Fatal(err)
	}

	// What isn't allowed is asked, a no holds and a yes counts once.
	for _, yes := range []bool{false, true} {
		if err := c.Send(t.Context(), s.Name, beyond); err != nil {
			t.Fatal(err)
		}
		now := until("asks", func(s session.Session) bool { return s.State != string(v1.SessionRunning) })
		t.Log(now.State, now.Ask)
		if now.State != string(v1.SessionNeedsYou) {
			last()
			t.Fatal("it didn't ask")
		}
		if err := c.Send(t.Context(), s.Name, "hm"); err == nil {
			t.Error("sent past its question")
		}
		if err := c.Answer(t.Context(), s.Name, yes); err != nil {
			t.Fatal(err)
		}
		until("after the answer", func(s session.Session) bool {
			if s.State == string(v1.SessionNeedsYou) && !yes {
				_ = c.Answer(t.Context(), s.Name, false)
			}
			return done(s)
		})
		if _, err := os.Stat(outside); (err == nil) != yes {
			t.Errorf("yes %v: %v", yes, err)
		}
	}
	last()

	// Open elsewhere: another server has it.
	other := newCodex()
	other.temp = nil
	o := &client{other}
	if err := c.Send(t.Context(), s.Name, "Answer with the one word: plum"); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Chat(t.Context(), s.Name); err != nil {
		t.Error("reading one that is open elsewhere:", err)
	}
	err = o.Send(t.Context(), s.Name, "Answer with the one word: fig")
	or, _ := other.find(t.Context(), s.Name)
	t.Logf("elsewhere: %v; %s %s %q", err, or.State, or.Owner, or.Note)
	if err == nil || or.Owner != session.InCodex {
		t.Error("it wrote to a session that another program has")
	}
	other.srv.(interface{ Close() }).Close()
	until("answered", done)
	if n, err := c.Rename(t.Context(), s.Name, "shalom throwaway two"); err != nil || n != "shalom throwaway two" {
		t.Error(n, err)
	}
	if _, err := x.find(t.Context(), s.Name); err != nil {
		t.Error("not known by its old name:", err)
	}
}
