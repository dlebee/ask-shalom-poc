package local

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

func TestActive(t *testing.T) {
	c, _, home := machine(t)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	dir := filepath.Join(home, "projects", "p")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	said := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	line := func(kind string, at time.Time, more string) string {
		return `{"type":"` + kind + `","timestamp":"` + at.Format(time.RFC3339) + `"` + more + "}\n"
	}
	talk := line("user", said.Add(-time.Hour), "") + line("assistant", said, `,"uuid":"last"`) +
		line("user", said.Add(time.Hour), `,"isMeta":true`) + line("system", said.Add(2*time.Hour), "") + `{"type":"assis`
	if err := os.WriteFile(filepath.Join(dir, "talked.jsonl"), []byte(talk), 0o600); err != nil {
		t.Fatal(err)
	}
	started := said.Add(-48 * time.Hour)
	rows := []row{{id: "talked"}, {id: "recorded"}, {id: "new"}}
	for i := range rows {
		rows[i].Session = session.Session{Started: started}
	}
	later := said.Add(24 * time.Hour)
	recs := map[string]record{"talked": {ActiveAt: said.Add(-time.Minute).UnixMilli()}, "recorded": {ActiveAt: later.UnixMilli()}}
	c.c.active(rows, recs)
	wait := func(state, message, want string) {
		t.Helper()
		r := recs["talked"]
		r.Last.Category, r.Last.Needs, r.Last.Message = "blocked", "Pick\n a colour", message
		one := []row{{id: "talked", Session: session.Session{State: state}}}
		c.c.active(one, map[string]record{"talked": r})
		if one[0].Waiting != want {
			t.Errorf("%s, after %q: waiting %q, want %q", state, message, one[0].Waiting, want)
		}
	}
	wait("idle", "last", "Pick a colour")
	wait(session.Asleep, "last", "Pick a colour")
	wait("running", "last", "")
	wait("idle", "earlier", "") // something was said since
	for i, want := range []time.Time{said, later, started} {
		if !rows[i].Active.Equal(want) {
			t.Errorf("%s: %v, want %v", rows[i].id, rows[i].Active, want)
		}
	}
}

func TestHandled(t *testing.T) {
	c, list, home := machine(t)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	for _, d := range []string{"projects/p", "desktop/o/u", "app"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stop := func(message string) {
		t.Helper()
		for f, b := range map[string]string{
			"projects/p/one-1.jsonl":     `{"type":"assistant","uuid":"` + message + `","timestamp":"2026-12-20T10:00:00Z"}` + "\n",
			"desktop/o/u/local_one.json": `{"sessionId":"local_one","cliSessionId":"one-1","title":"One","cwd":"` + home + `/app","postTurnSummary":{"status_category":"blocked","needs_action":"Press Send","summarizes_uuid":"` + message + `"}}`,
		} {
			if err := os.WriteFile(filepath.Join(home, f), []byte(b), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	waits := func(want string) {
		t.Helper()
		ss, err := c.List(t.Context())
		if err != nil || len(ss) != 1 || ss[0].Waiting != want {
			t.Fatalf("%+v %v, want waiting %q", ss, err, want)
		}
	}
	*list = []listed{{home + "/app", "One", "one-1", 1000, "idle", 0}}
	stop("first")
	waits("Press Send")
	if err := c.Handled(t.Context(), "One"); err != nil {
		t.Fatal(err)
	}
	waits("")
	stop("second-one") // it stopped with something new
	waits("Press Send")
}

func TestSpoken(t *testing.T) {
	m := entry([]byte(`{"type":"user","uuid":"a","message":{"content":"<system-reminder>\nx\n</system-reminder>\n\nSpoken on a voice call, by a caller who may not know of the latest messages above: I will send it: now."}}`), map[string]call{})
	if len(m) != 1 || m[0].Text != "I will send it: now." {
		t.Fatalf("%+v", m)
	}
}
