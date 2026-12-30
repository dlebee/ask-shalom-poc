package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

func TestSaysWaits(t *testing.T) {
	for text, want := range map[string]bool{
		"I'm waiting for the Windows session to finish.": true, "Waiting on Kevaso rc.31 publish; menu live": true, "I'll go on once it is done.": true, "I continue when they reply.": true,
		"I'm waiting for your answer.": false, "Not waiting for anything.": false, "All done.": false, "It waits for you to press Run.": false,
	} {
		if saysWaits(text) != want {
			t.Errorf("%q: %v", text, !want)
		}
	}
}

func TestWaitsOn(t *testing.T) {
	dir := t.TempDir()
	c := &claude{paths: map[string]string{}}
	r := func(id, state, waiting string) row {
		return row{id: id, host: "local_" + id, Session: session.Session{Name: id, State: state, Waiting: waiting}}
	}
	rows := []row{r("busy", "running", ""), r("asks", "needs-you", ""), r("calm", "idle", "")}
	wrote := func(to string) string {
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"SendMessage","input":{"to":"local_` + to + `","message":"x"}}]}}`
	}
	notify := `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"SendMessage","input":{"to":"local_busy","notify_when_idle":true}}]}}`
	says := func(s string) string {
		return `{"type":"assistant","message":{"content":[{"type":"text","text":"` + s + `"}]}}`
	}
	from := func(kind, who string) string {
		return `{"type":"user","origin":{"kind":"` + kind + `","from":"` + who + `"},"message":{"content":"hi"}}`
	}
	want := map[string]string{}
	add := func(id, on, state, waiting string, lines ...string) {
		p := filepath.Join(dir, id+".jsonl")
		if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
			t.Fatal(err)
		}
		c.paths[id], want[id] = p, on
		rows = append(rows, r(id, state, waiting))
	}
	const wait = "I'm waiting for that session."
	add("waits", "busy", "idle", "", from("human", ""), wrote("busy"), says(wait))
	add("both", "busy asks", "asleep", "", wrote("busy"), wrote("asks"), says(wait))
	add("told", "busy", "idle", "", notify, says("Sent."))
	add("fyi", "", "idle", "", wrote("busy"), says("I let it know. All done."))
	add("answered", "", "idle", "", wrote("busy"), from("peer", "local_busy"), says(wait))
	add("moved on", "", "idle", "", wrote("busy"), from("human", ""), says(wait))
	add("stopped", "", "idle", "", wrote("calm"), says(wait))
	add("needs you", "", "idle", "Pick one", wrote("busy"), says(wait))
	add("at work", "", "running", "", wrote("busy"), says(wait))
	add("lead", "woken", "idle", "", says("Started them."))
	add("woken", "", "running", "")
	add("own task", "", "running", "") // started by lead, a task of its own: what the dotted line was wrong about
	recs := map[string]record{}
	for id, more := range map[string]string{"woken": `,"wakeParent":true`, "own task": `,"sideSession":true`} {
		var rec record
		if err := json.Unmarshal([]byte(`{"sessionId":"x","spawnedFrom":{"sessionId":"local_lead"`+more+`}}`), &rec); err != nil {
			t.Fatal(err)
		}
		recs[id] = rec
	}
	c.waitsOn(rows, recs)
	for _, x := range rows {
		if got := strings.Join(x.WaitsOn, " "); got != want[x.Name] {
			t.Errorf("%s waits on %q, want %q", x.Name, got, want[x.Name])
		}
	}
	// Read again only after a change.
	if err := os.WriteFile(c.paths["waits"], []byte(says("Done.")), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(c.paths["waits"], time.Now(), time.Now().Add(time.Second))
	if len(c.others(c.paths["waits"]).open) != 0 {
		t.Error("read from before")
	}
}
