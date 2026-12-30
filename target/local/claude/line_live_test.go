package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// TestRestartForReal: one process starts a session and is gone, as the app when it is restarted. The next one has it at once: it
// changes the model and gives it a message while it is at work.
func TestRestartForReal(t *testing.T) {
	if os.Getenv("LOCAL_RESTART") == "" {
		t.Skip("LOCAL_RESTART=1 starts a throwaway Claude session")
	}
	dir := os.Getenv("LOCAL_RESTART_DIR")
	first := dir != ""
	if !first {
		dir = here.Real(t.TempDir())
	}
	cl := newClaude()
	cl.temp, cl.desktop, cl.done, cl.mods = nil, filepath.Join(dir, "none"), filepath.Join(dir, "handled.json"), filepath.Join(dir, "mods")
	c := &client{c: cl}
	const name = "Throwaway restart"
	if first {
		if _, err := c.Start(t.Context(), session.StartRequest{Name: name, Workspace: dir, Pick: &session.ModelPick{Model: "haiku"},
			Prompt: "Run `sleep 9` as one Bash command in the foreground. Then say done."}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Second)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run", "^TestRestartForReal$", "-test.v")
	cmd.Env = append(os.Environ(), "LOCAL_RESTART_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	id := cl.forks()[0].Claude
	t.Cleanup(func() {
		if f := transcript(cl.home, id); f != "" {
			_ = os.RemoveAll(filepath.Dir(f)) // that folder's only
		}
	})
	one := func() session.Session {
		t.Helper()
		ss, err := c.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range ss {
			if s.Name == name {
				return s
			}
		}
		t.Fatal("it isn't listed")
		return session.Session{}
	}
	until := func(what string, most time.Duration, is func(session.Session) bool) {
		t.Helper()
		start := time.Now()
		for !is(one()) {
			if time.Since(start) > most {
				t.Fatalf("never %s: %+v", what, one())
			}
			time.Sleep(300 * time.Millisecond)
		}
		t.Logf("%s after %.1f s", what, time.Since(start).Seconds())
	}
	if s := one(); s.State != "running" || s.Owner != session.InShalom {
		t.Fatalf("%+v", s)
	}
	if err := c.SetModel(t.Context(), name, session.ModelPick{Model: "sonnet"}); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(t.Context(), name, "Also say the word pineapple in your last answer."); err != nil {
		t.Fatal(err)
	}
	until("done", 60*time.Second, func(s session.Session) bool { return s.State == "idle" })
	chat, err := cl.talk.read(transcript(cl.home, id))
	if err != nil {
		t.Fatal(err)
	}
	last := chat.Messages[len(chat.Messages)-1]
	t.Logf("%s, on %s", last.Text, one().Model)
	if !strings.Contains(strings.ToLower(last.Text), "pineapple") || !strings.Contains(one().Model, "sonnet") {
		t.Error("the message or the model didn't get there")
	}
}
