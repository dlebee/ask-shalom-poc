package acpagent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCount(t *testing.T) {
	home := t.TempDir()
	p := Grok()
	p.home, p.temp, p.counts.Path = home, nil, filepath.Join(home, "numbers.json")
	p.rows, p.at = []row{}, time.Now().Add(time.Hour) // nothing is listed, and Grok isn't asked
	put := func(name, text string) {
		f := filepath.Join(home, ".grok", name)
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("agent-host/sessions/aaaa/meta.json", `{"sessionId":"aaaa","title":"Shop","workspacePaths":["`+home+`/shop"]}`)
	first := `{"turnId":"1","endedAt":"2026-12-30T12:01:00Z","modelCalls":2,"modelUsage":{"grok-x":{"inputTokens":100,"cachedReadTokens":70,"cacheCreationTokens":10,"outputTokens":5}}}`
	put("agent-host/sessions/aaaa/usage.json", `{"turns":[`+first+`]}`)
	put("sessions/shop/prompt_history.jsonl", `{"timestamp":"2026-12-30T12:00:00Z","session_id":"aaaa","prompt":"x"}
{"timestamp":"2026-12-30T12:00:30Z","session_id":"aaaa","prompt":"sent while it worked"}
{"timestamp":"2026-12-30T12:01:00.1Z","session_id":"aaaa","prompt":"x"}
{"timestamp":"2026-12-30T12:00:10Z","session_id":"bbbb","prompt":"x"}
`)
	c := &client{p}
	all, err := c.Stats(context.Background(), nil)
	if err != nil || len(all) != 1 {
		t.Fatalf("%v %+v", err, all)
	}
	day := time.Date(2026, 12, 30, 12, 1, 0, 0, time.UTC).Local().Format(time.DateOnly)
	u := all[0].Days[day]
	if k := u.Models["grok-x"]; k.Input != 20 || k.Read != 70 || k.Written != 10 || k.Output != 5 {
		t.Errorf("tokens: %+v", k)
	}
	if u.Messages != 1 || u.Answers != 2 || u.Work != 60_000 || all[0].Name != "Shop" || all[0].Workspace != "shop" {
		t.Errorf("%+v", all[0])
	}

	// The file is written anew at each turn: nothing counts twice. The second turn was stopped, and what it took came apart.
	put("agent-host/sessions/aaaa/usage.json", `{"turns":[`+first+`,{"turnId":"2","endedAt":"2026-12-30T12:01:40Z"},{"turnId":"usage:2","endedAt":"2026-12-30T12:01:40Z","modelCalls":1,"modelUsage":{"grok-x":{"outputTokens":3}}}]}`)
	all, _ = c.Stats(context.Background(), nil)
	if u = all[0].Days[day]; u.Messages != 2 || u.Answers != 3 || u.Models["grok-x"].Output != 8 || u.Work < 99_000 || u.Work > 100_000 {
		t.Errorf("%+v", u)
	}
	if (&client{Cursor()}).Counts() {
		t.Error("Cursor's are not counted")
	}
}
