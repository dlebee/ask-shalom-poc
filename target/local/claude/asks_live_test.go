package claude

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// TestAsksForReal: a new session runs a command without asking; told to ask while it works, it asks before the next one.
func TestAsksForReal(t *testing.T) {
	if os.Getenv("LOCAL_ASKS") == "" {
		t.Skip("LOCAL_ASKS=1 starts throwaway Claude sessions")
	}
	for _, model := range []string{"haiku", "sonnet"} {
		t.Run(model, func(t *testing.T) {
			t.Parallel()
			dir := here.Real(t.TempDir())
			cl := newClaude()
			cl.temp, cl.desktop, cl.done = nil, filepath.Join(dir, "none"), filepath.Join(dir, "handled.json")
			c := &client{c: cl}
			s, err := c.Start(t.Context(), session.StartRequest{Name: "Throwaway asks " + model, Workspace: dir, Pick: &session.ModelPick{Model: model},
				Prompt: "Run these as three separate Bash commands in the foreground, one after the other, exactly as written: `python3 -c \"open('one','w')\"` then `sleep 9` then `python3 -c \"open('two','w')\"`. Then say done."})
			if err != nil {
				t.Fatal(err)
			}
			id := cl.forks()[0].Claude
			t.Cleanup(func() {
				if f := transcript(cl.home, id); f != "" {
					_ = os.RemoveAll(filepath.Dir(f)) // that folder's only
				}
			})
			told := false
			for end := time.Now().Add(75 * time.Second); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
				all, err := c.List(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				for _, x := range all {
					if x.Name != s.Name {
						continue
					}
					_, one := os.Stat(filepath.Join(dir, "one"))
					_, two := os.Stat(filepath.Join(dir, "two"))
					switch {
					case x.State == "needs-you" && !told:
						t.Fatalf("it asked: %s", x.Ask)
					case x.State == "needs-you":
						t.Logf("asks now: %s", x.Ask)
						if err := c.Stop(t.Context(), s.Name); err != nil || two == nil {
							t.Error(err, two)
						}
						return
					case two == nil:
						t.Fatal("it didn't ask before the second")
					case one == nil && !told:
						if err := c.SetAsks(t.Context(), s.Name, session.AsksAlways); err != nil {
							t.Fatal(err)
						}
						told = true
					}
				}
			}
			t.Fatal("too long")
		})
	}
}
