package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// TestBackgroundForReal sends a message to a session that has answered, and still has a command running behind it.
func TestBackgroundForReal(t *testing.T) {
	if os.Getenv("LOCAL_ASIDE") == "" {
		t.Skip("LOCAL_ASIDE=1 starts a throwaway Claude session (haiku)")
	}
	dir, id := here.Real(t.TempDir()), newID()
	cmd := exec.Command("claude", "-p", "--model", "haiku", "--session-id", id, "Reply only: ok")
	cmd.Dir, cmd.Env = dir, ownEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %.300s", err, out)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(transcript(newClaude().home, id))) }) // that folder's only
	start := time.Now()
	open := make(chan []ask, 9)
	r, err := startClaude(job{id: id, dir: dir, model: "haiku", mode: "manual", asks: func(a []ask) { open <- a },
		text: "Use Bash with run_in_background true, once, for: sleep 20; touch late.txt . Then at once reply: started"})
	if err != nil {
		t.Fatal(err)
	}
	gone := make(chan error, 1)
	go func() { gone <- r.wait() }()
	go func() {
		for a := range open {
			if len(a) > 0 {
				_ = a[0].reply(true, "")
			}
		}
	}()
	time.Sleep(14 * time.Second) // it has answered
	if !r.more("Use the Write tool to write a file said.txt with the word yes in it.", nil, false) {
		t.Fatal("didn't take it")
	}
	select {
	case err := <-gone:
		t.Logf("ended after %v: %v", time.Since(start).Round(time.Second), err)
	case <-time.After(45 * time.Second):
		r.stop()
		t.Fatal("never ended")
	}
	for _, f := range []string{"said.txt", "late.txt"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Error(err)
		}
	}
}
