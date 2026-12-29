package local

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

func TestFamily(t *testing.T) {
	c, list, home := machine(t)
	dir := filepath.Join(c.c.desktop, "org", "user")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	put := func(id, title, from string, more map[string]any) {
		t.Helper()
		r := map[string]any{"sessionId": "local_" + id, "cliSessionId": id + "-claude", "title": title, "cwd": home + "/app", "createdAt": 1000}
		if from != "" {
			r["forkedFromSessionId"] = "local_" + from
		}
		for k, v := range more {
			r[k] = v
		}
		b, _ := json.Marshal(r)
		if err := os.WriteFile(filepath.Join(dir, "local_"+id+".json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(home+"/app", 0o755); err != nil {
		t.Fatal(err)
	}
	gone := map[string]any{"isArchived": true}
	put("main", "Main", "", nil)
	put("fork", "Awake fork", "main", nil)
	put("nap", "Asleep fork", "main", nil)
	put("deep", "Fork of a fork", "nap", nil)
	put("over", "Fork of an archived fork", "old", nil)
	put("old", "Archived fork", "main", gone)
	put("side", "Side chat", "", map[string]any{"spawnedFrom": map[string]any{"sessionId": "local_main", "btw": true}})
	put("started", "Started from it", "", map[string]any{"spawnedFrom": map[string]any{"sessionId": "local_main"}})
	put("alone", "Asleep, no family", "", nil)
	put("head", "Asleep head", "", nil)
	put("kid", "Its awake fork", "head", nil)
	put("lost", "Parent archived", "past", nil)
	put("past", "Archived head", "", gone)
	put("lost2", "Asleep, parent archived", "past", nil)
	put("a", "Circle a", "b", nil)
	put("b", "Circle b", "a", nil)
	put("moved", "On another computer", "", map[string]any{"cwd": home + "/elsewhere"})
	put("stale", "Long ago", "main", nil)
	long := time.Now().Add(-2 * keepFor)
	if err := os.Chtimes(filepath.Join(dir, "local_stale.json"), long, long); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "local_broken.json"), []byte(`{"sessionId`), 0o600); err != nil {
		t.Fatal(err)
	}
	for i, n := range []string{"main Main", "fork Awake fork", "kid Its awake fork", "lost Parent archived", "terminal In a terminal"} {
		id, name, _ := strings.Cut(n, " ")
		*list = append(*list, listed{home + "/app", name, id + "-claude", int64(i), "idle", 0})
	}
	check := func(want map[string]string) {
		t.Helper()
		ss, err := c.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, s := range ss {
			got[s.Name] = s.State + " " + s.Parent
		}
		for n, w := range want {
			if got[n] != w {
				t.Errorf("%s: %q, want %q", n, got[n], w)
			}
		}
		if len(got) != len(want) {
			t.Errorf("%d sessions: %v", len(got), got)
		}
	}
	want := map[string]string{
		"Main": "idle ", "Awake fork": "idle Main", "Asleep fork": "asleep Main", "Fork of a fork": "asleep Main",
		"Fork of an archived fork": "asleep Main", "Started from it": "asleep Main", "Asleep head": "asleep ",
		"Its awake fork": "idle Asleep head", "Asleep, no family": "asleep ", "Asleep, parent archived": "asleep ", "Circle a": "asleep ", "Circle b": "asleep ", "Parent archived": "idle ", "In a terminal": "idle ",
	}
	check(want)
	from := func(name string) string {
		ss, _ := c.List(t.Context())
		for _, s := range ss {
			if s.Name == name {
				return s.From
			}
		}
		return "not listed"
	}
	if a, b := from("Fork of a fork"), from("Asleep fork"); a != "Asleep fork" || b != "" {
		t.Errorf("from %q, %q", a, b)
	}
	put("nap", "Asleep fork", "main", gone) // archived meanwhile
	delete(want, "Asleep fork")
	check(want)
	if a := from("Fork of a fork"); a != "" { // its head is now the closest
		t.Errorf("from %q", a)
	}
}

func TestWaitsOn(t *testing.T) {
	const idle, running, needs = "idle", "running", "needs-you"
	r := func(id, state, waiting string) row {
		return row{id: id, host: "local_" + id, Session: session.Session{Name: id, State: state, Waiting: waiting}}
	}
	rec := func(from string, more string) (out record) {
		if err := json.Unmarshal([]byte(`{"sessionId":"x","spawnedFrom":{"sessionId":"local_`+from+`"`+more+`}}`), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	rows := []row{
		r("lead", idle, ""), r("a", running, ""), r("b", needs, ""), r("done", idle, ""), r("mine", running, ""), r("side", running, ""), r("quiet", running, ""),
		r("busy", running, ""), r("c", running, ""), r("stuck", idle, "Pick one"), r("d", running, ""), r("lone", running, ""),
	}
	waitsOn(rows, map[string]record{
		"a": rec("lead", ""), "b": rec("lead", `,"wakeParent":true`), "done": rec("lead", ""), "mine": rec("lead", `,"userFork":true`), "side": rec("lead", `,"btw":true`), "quiet": rec("lead", `,"wakeParent":false`),
		"c": rec("busy", ""), "d": rec("stuck", ""), "lone": rec("gone", ""),
	})
	for _, x := range rows {
		want := ""
		if x.Name == "lead" {
			want = "a b"
		}
		if got := strings.Join(x.WaitsOn, " "); got != want {
			t.Errorf("%s waits on %q, want %q", x.Name, got, want)
		}
	}
}
