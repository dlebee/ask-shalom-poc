package local

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/target"
)

func TestArchive(t *testing.T) {
	c, list, home := machine(t)
	c.c.mods = filepath.Join(home, "mods")
	c.c.alive = func(int) bool { return true }
	write := func(f, b string) {
		t.Helper()
		f = filepath.Join(home, f)
		if err := errors.Join(os.MkdirAll(filepath.Dir(f), 0o755), os.WriteFile(f, []byte(b), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.MkdirAll(home+"/app", 0o755)
	*list = []listed{{home + "/app", "Other", "other-1", 1000, "idle", 7}, {home + "/app", "Mine", "mine-1", 1000, "idle", 8},
		{home + "/app", "Busy", "busy-1", 1000, "busy", 9}, {home + "/app", "Terminal", "term-1", 1000, "idle", 10}}
	for _, n := range []string{"other", "mine", "busy"} {
		write("desktop/o/u/local_"+n+".json", fmt.Sprintf(`{"sessionId":"local_%s","cliSessionId":"%s-1","title":"x","cwd":%q}`, n, n, home+"/app"))
	}
	if _, err := c.Archive(t.Context(), "Terminal"); !errors.Is(err, target.ErrArchiveHere) {
		t.Fatal(err)
	}
	if _, err := c.Archive(t.Context(), "Busy"); err == nil || !strings.Contains(err.Error(), "still at work") {
		t.Fatal(err)
	}
	write("mods/mine-1.json", `{"id":"mine-1","pid":8}`) // a link of before
	if _, err := c.Archive(t.Context(), "Mine"); err != errNoLink {
		t.Fatal(err)
	}
	// Both can: another than itself is asked.
	write("mods/mine-1.json", `{"id":"mine-1","pid":8,"can":"archive"}`)
	write("mods/other-1.json", `{"id":"other-1","pid":7,"can":"archive"}`)
	answer := func(how, text string) chan string {
		got := make(chan string, 1)
		go func() {
			for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
				if f, _ := filepath.Glob(filepath.Join(home, "mods", "*.in", "*.archive")); len(f) == 1 {
					b, _ := os.ReadFile(f[0])
					_ = os.Remove(f[0])
					_ = os.WriteFile(strings.TrimSuffix(f[0], ".archive")+how, []byte(text), 0o600)
					got <- filepath.Base(filepath.Dir(f[0])) + string(b)
					return
				}
			}
			got <- "nothing asked"
		}()
		return got
	}
	got := answer(".done", "")
	id, err := c.Archive(t.Context(), "Mine")
	if g := <-got; err != nil || id != "local_mine" || g != `other-1.in{"archive":true,"session":"local_mine"}` {
		t.Fatal(id, err, g)
	}
	got = answer(".refused", "It is pinned.")
	if err := c.Unarchive(t.Context(), id); err == nil || err.Error() != "Claude didn't do it: It is pinned" {
		t.Fatal(err)
	}
	if g := <-got; !strings.Contains(g, `"archive":false`) {
		t.Fatal(g)
	}
	if left, _ := filepath.Glob(filepath.Join(home, "mods", "*.in", "*")); len(left) > 0 {
		t.Fatal(left)
	}
}

// desktopTools stands in for Claude Desktop: its two tools write down what they were asked.
const desktopTools = `import json, sys
for line in sys.stdin:
    m = json.loads(line); i = m.get("id"); r = {}
    if i is None: continue
    if m["method"] == "initialize": r = {"protocolVersion": m["params"]["protocolVersion"], "capabilities": {"tools": {}}, "serverInfo": {"name": "x", "version": "1"}}
    if m["method"] == "tools/list": r = {"tools": [{"name": n, "description": n, "inputSchema": {"type": "object"}} for n in ("archive_session", "unarchive_session")]}
    if m["method"] == "tools/call":
        p = m["params"]; bad = p["name"] == "unarchive_session"
        open(sys.argv[1], "a").write(json.dumps([p["name"], p["arguments"].get("session_id")]) + "\n")
        r = {"content": [{"type": "text", "text": "It is not archived." if bad else "Archived."}], "isError": bad}
    print(json.dumps({"jsonrpc": "2.0", "id": i, "result": r}), flush=True)
`

func desktopConfig(t *testing.T, dir string) (config, asked string) {
	t.Helper()
	script, asked := filepath.Join(dir, "desktop.py"), filepath.Join(dir, "asked")
	b, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"ccd_session_mgmt": map[string]any{"command": "python3", "args": []string{script, asked}}}})
	config = filepath.Join(dir, "mcp.json")
	if err := errors.Join(os.WriteFile(script, []byte(desktopTools), 0o600), os.WriteFile(config, b, 0o600)); err != nil {
		t.Fatal(err)
	}
	return config, asked
}
