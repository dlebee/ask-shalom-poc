package claude

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHelpers(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	started := now.Add(-time.Hour)
	add := func(id, note string, wrote time.Time) {
		f := filepath.Join(dir, "s1", "subagents", "agent-"+id)
		_ = os.MkdirAll(filepath.Dir(f), 0o700)
		for name, text := range map[string]string{f + ".meta.json": note, f + ".jsonl": "{}\n"} {
			if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			_ = os.Chtimes(name, wrote, wrote)
		}
	}
	add("a", `{"agentType":"Explore","description":"Find  the tests"}`, now)
	add("b", `{"agentType":"Explore"}`, now.Add(-5*time.Minute))
	add("done", `{"description":"x","finished":true}`, now)
	add("stopped", `{"description":"x"}`, now.Add(-20*time.Minute))
	add("broken", `{`, now)
	c := &claude{now: func() time.Time { return now }}
	path := filepath.Join(dir, "s1.jsonl")
	got := c.helpers(path, started)
	if len(got) != 2 || got[0].ID != "a" || got[0].Task != "Find the tests" || got[1].Task != "Explore" {
		t.Fatalf("got %+v", got)
	}
	if got := c.helpers(path, now.Add(-time.Minute)); len(got) != 1 {
		t.Fatalf("those of before the program started are gone with it: %+v", got)
	}
	if got := c.helpers("", started); got != nil {
		t.Fatalf("no conversation: %+v", got)
	}
}
