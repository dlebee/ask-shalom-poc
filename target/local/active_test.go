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
	talk := line("user", said.Add(-time.Hour), "") + line("assistant", said, "") +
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
	for i, want := range []time.Time{said, later, started} {
		if !rows[i].Active.Equal(want) {
			t.Errorf("%s: %v, want %v", rows[i].id, rows[i].Active, want)
		}
	}
}
