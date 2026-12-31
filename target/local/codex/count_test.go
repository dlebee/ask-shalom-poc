package codex

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/target/local/tally"
)

func TestCount(t *testing.T) {
	home := t.TempDir()
	c := newCodex()
	c.home, c.temp, c.counts = home, nil, tally.Book{Path: filepath.Join(home, "numbers.json")}
	c.rows, c.rowsAt = []row{}, time.Now().Add(time.Hour) // nothing is listed, and Codex isn't asked
	dir := filepath.Join(home, ".codex", "sessions", "2026", "12", "30")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 30, 12, 0, 0, 0, time.Local)
	at := func(sec int, typ, payload string) string {
		return fmt.Sprintf(`{"timestamp":%q,"type":%q,"payload":%s}`+"\n", start.Add(time.Duration(sec)*time.Second).UTC().Format(time.RFC3339Nano), typ, payload)
	}
	record := func(sec int, thread string) string {
		return at(sec, "token_usage_record", `{"thread_id":"`+thread+`","model":"gpt-x","usage":{"input_tokens":100,"cached_input_tokens":70,"cache_write_input_tokens":10,"output_tokens":5}}`)
	}
	item := func(sec int, thread, item string) string {
		return at(sec, "event_msg", `{"type":"item_completed","thread_id":"`+thread+`","item":`+item+`}`)
	}
	write := func(name, text string) {
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(text); err != nil {
			t.Fatal(err)
		}
	}
	mine := at(0, "session_meta", `{"id":"aaaa","cwd":"`+home+`/shop"}`) + at(0, "event_msg", `{"type":"task_started"}`) +
		item(1, "aaaa", `{"type":"UserMessage"}`) + record(10, "aaaa") + item(20, "aaaa", `{"type":"CommandExecution"}`) + item(20, "aaaa", `{"type":"Reasoning"}`)
	write("a.jsonl", mine+`{"timestamp":"2026-`) // it is being written
	write("b.jsonl", at(30, "session_meta", `{"id":"bbbb","parent_thread_id":"aaaa","cwd":"`+home+`/shop"}`)+at(30, "session_meta", `{"id":"aaaa","cwd":"x"}`)+
		record(30, "aaaa")+item(30, "aaaa", `{"type":"CommandExecution"}`)+record(31, "bbbb")) // the first two are copied
	write("../../../../session_index.jsonl", `{"id":"aaaa","thread_name":"Shop"}`+"\n")

	all, err := (&client{c}).Stats(context.Background(), nil)
	if err != nil || len(all) != 1 {
		t.Fatalf("%v %+v", err, all)
	}
	s, u := all[0], all[0].Days["2026-12-30"]
	if k := u.Models["gpt-x"]; k.Input != 20 || k.Read != 70 || k.Written != 10 || k.Output != 5 {
		t.Errorf("tokens: %+v", k)
	}
	if u.Answers != 1 || u.Messages != 1 || u.Tools["Commands"] != 1 || len(u.Tools) != 1 || u.Work != 20_000 {
		t.Errorf("%+v", u)
	}
	if h := s.HelperDays["2026-12-30"]; s.Helpers != 1 || h.Answers != 1 || len(h.Tools) != 0 {
		t.Errorf("a sub-agent counts what it did itself: %d %+v", s.Helpers, h)
	}
	if s.Name != "Shop" || s.Workspace != "shop" || s.Listed {
		t.Errorf("%+v", s)
	}

	// It goes on, waits an hour for its user, is archived, and the sub-agent's file is deleted. The app was started anew.
	write("a.jsonl", `"}`+"\n"+record(3620, "aaaa")+at(3621, "event_msg", `{"type":"task_complete"}`)+record(9000, "aaaa"))
	old := filepath.Join(home, ".codex", "archived_sessions")
	if err := os.Mkdir(old, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "a.jsonl"), filepath.Join(old, "a.jsonl")); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(dir, "b.jsonl"))
	c.counts = tally.Book{Path: c.counts.Path}
	all, err = (&client{c}).Stats(context.Background(), nil)
	if err != nil || len(all) != 1 {
		t.Fatalf("%v %+v", err, all)
	}
	if u = all[0].Days["2026-12-30"]; u.Answers != 3 || u.Messages != 1 || u.Work != 20_000+600_000+1000 || all[0].Helpers != 1 {
		t.Errorf("%+v", all[0])
	}
}
