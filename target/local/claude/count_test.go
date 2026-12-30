package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

// log makes the lines Claude Code writes, with made-up words.
type log struct{ session, cwd string }

func (w log) line(kind string, at time.Time, more string) string {
	return fmt.Sprintf(`{"parentUuid":null,"isSidechain":false,"type":%q,%s,"timestamp":%q,"cwd":%q,"sessionId":%q}`+"\n", kind, more, at.UTC().Format(time.RFC3339Nano), w.cwd, w.session)
}
func (w log) says(at time.Time, text string) string {
	b, _ := json.Marshal(text)
	return w.line("user", at, `"message":{"role":"user","content":`+string(b)+`}`)
}
func (w log) result(at time.Time) string {
	return w.line("user", at, `"message":{"role":"user","content":[{"tool_use_id":"t","type":"tool_result","content":"`+strings.Repeat("x", 300<<10)+`"}]}`)
}
func (w log) answer(at time.Time, id, model string, out int, part string) string {
	return w.line("assistant", at, fmt.Sprintf(`"message":{"model":%q,"id":%q,"type":"message","role":"assistant","content":[%s],"usage":{"input_tokens":1,"output_tokens":%d,"cache_creation_input_tokens":10,"cache_read_input_tokens":100}}`, model, id, part, out))
}

const (
	words = `{"type":"text","text":"made up"}`
	bash  = `{"type":"tool_use","id":"t","name":"Bash","input":{}}`
	edit  = `{"type":"tool_use","id":"u","name":"Edit","input":{}}`
)

// counting is a computer with made-up conversations.
func counting(t *testing.T) (*client, func(path, text string), func() map[string]session.Stats) {
	c, _, home := machine(t)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	put := func(path, text string) {
		t.Helper()
		path = filepath.Join(home, "projects", path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(text); err != nil {
			t.Fatal(err)
		}
	}
	read := func() map[string]session.Stats {
		t.Helper()
		c.c.counts.files = nil // from the file with the numbers, as after a start
		ss, err := c.Stats(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]session.Stats{}
		for _, s := range ss {
			out[s.ID] = s
		}
		return out
	}
	return c, put, read
}

func sumOf(days map[string]session.Used) (u session.Used) {
	for _, d := range days {
		u.Add(d)
	}
	return u
}

// told is a sum in one line.
func told(days map[string]session.Used) string {
	u := sumOf(days)
	t := u.Tokens()
	return fmt.Sprintf("%d said, %d answers, %d/%d/%d/%d tokens, tools %v, %v", u.Messages, u.Answers, t.Input, t.Output, t.Written, t.Read, u.Tools, time.Duration(u.Work)*time.Millisecond)
}

func is(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s:\n got %s\nwant %s", what, got, want)
	}
}

var noon = time.Date(2026, 12, 20, 12, 0, 0, 0, time.Local)

func TestCount(t *testing.T) {
	c, put, read := counting(t)
	w := log{"one", c.c.home + "/shop"}
	at := func(s int) time.Time { return noon.Add(time.Duration(s) * time.Second) }
	put("p/one.jsonl", w.says(at(0), "hello")+
		`{"type":"api-request","sessionId":"one","body":"`+strings.Repeat("y", 1000)+`"}`+"\n"+
		w.answer(at(10), "a", "m1", 5, words)+w.answer(at(12), "a", "m1", 7, bash)+w.answer(at(13), "a", "m1", 7, edit)+ // one answer
		w.result(at(20))+
		w.answer(at(30), "b", "m2", 1, bash)+
		w.line("assistant", at(31), `"isApiErrorMessage":true,"message":{"id":"z","model":"<synthetic>","content":[`+words+`],"usage":{}}`)+
		w.line("attachment", at(32), `"attachment":{"type":"queued_command","prompt":"and this","commandMode":"prompt","origin":{"kind":"human"}}`)+
		w.line("attachment", at(33), `"attachment":{"type":"queued_command","prompt":"by itself","commandMode":"prompt","origin":{"kind":"task-notification"}}`)+
		w.line("user", at(34), `"isMeta":true,"message":{"role":"user","content":"a note"}`)+
		w.line("user", at(35), `"origin":{"kind":"task-notification"},"message":{"role":"user","content":"a note"}`)+
		w.says(at(36), "<command-name>/model</command-name>")+
		w.says(at(37), "[Request interrupted by user]")+
		w.says(at(3600), "still there?")+
		w.answer(at(3600+3600), "c", "m1", 1, words)+ // the computer slept
		`{"type":"custom-title","customTitle":"The shop","sessionId":"one"}`+"\n")
	s := read()["one"]
	is(t, "one", told(s.Days), "3 said, 3 answers, 3/9/30/300 tokens, tools map[Bash:2 Edit:1], 10m30s")
	if u := sumOf(s.Days); u.Models["m1"].Output != 8 || u.Models["m2"].Output != 1 {
		t.Errorf("by model: %v", u.Models)
	}
	if s.Name != "The shop" || s.Workspace != "shop" || s.Listed || s.First != at(0).UnixMilli() || s.Last != at(7200).UnixMilli() {
		t.Errorf("%+v", s)
	}
}

func TestCountGrown(t *testing.T) {
	c, put, read := counting(t)
	w := log{"one", c.c.home + "/shop"}
	half := w.answer(noon.Add(3*time.Second), "a", "m", 9, edit)
	put("p/one.jsonl", w.says(noon, "hello")+w.answer(noon.Add(2*time.Second), "a", "m", 5, bash)+half[:40])
	is(t, "half a line", told(read()["one"].Days), "1 said, 1 answers, 1/5/10/100 tokens, tools map[Bash:1], 2s")
	// The rest of that line is of the answer before it. Then it goes on after midnight.
	next := noon.Add(12*time.Hour - time.Second)
	put("p/one.jsonl", half[40:]+w.says(next, "more")+w.answer(next.Add(3*time.Second), "b", "m", 1, words))
	s := read()["one"]
	is(t, "grown", told(s.Days), "2 said, 2 answers, 2/10/20/200 tokens, tools map[Bash:1 Edit:1], 6s")
	if s.Days["2026-12-20"].Answers != 1 || s.Days["2026-12-20"].Messages != 2 || s.Days["2026-12-21"].Answers != 1 {
		t.Errorf("by day: %v", s.Days)
	}
	path := filepath.Join(c.c.home, "projects", "p", "one.jsonl")
	if f := c.c.counts.files[path]; f.Done != f.Size {
		t.Errorf("read %d of %d", f.Done, f.Size)
	}

	// Only the new end is read: what was read before isn't looked at again.
	whole, _ := os.ReadFile(path)
	changed := append([]byte(strings.Replace(string(whole), `"name":"Bash"`, `"name":"Bush"`, 1)), w.answer(next.Add(5*time.Second), "c", "m", 1, bash)...)
	if err := os.WriteFile(path, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	is(t, "only the end", told(read()["one"].Days), "2 said, 3 answers, 3/11/30/300 tokens, tools map[Bash:2 Edit:1], 8s")

	// Another file in its place is read from its beginning.
	if err := os.WriteFile(path, []byte(w.says(noon, strings.Repeat("new ", 2000))+w.answer(noon.Add(time.Second), "n", "m", 1, words)), 0o600); err != nil {
		t.Fatal(err)
	}
	is(t, "another file", told(read()["one"].Days), "1 said, 1 answers, 1/1/10/100 tokens, tools map[], 1s")

	// One that is deleted keeps its numbers.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	is(t, "deleted", told(read()["one"].Days), "1 said, 1 answers, 1/1/10/100 tokens, tools map[], 1s")
}

func TestCountForks(t *testing.T) {
	c, put, read := counting(t)
	at := func(s int) time.Time { return noon.Add(time.Duration(s) * time.Second) }
	begins := func(w log) string {
		return w.says(at(0), "hello") + w.answer(at(2), "a", "m", 5, bash) + w.says(at(10), "and?") + w.answer(at(11), "b", "m", 5, words)
	}
	one, fork, own := log{"one", c.c.home + "/shop"}, log{"fork", c.c.home + "/other"}, log{"own", c.c.home + "/shop"}
	put("p/one.jsonl", begins(one))
	time.Sleep(20 * time.Millisecond)                                                                                    // the order the files are made in counts
	put("p/fork.jsonl", begins(one)+fork.says(at(100), "else")+fork.answer(at(101), "c", "m", 1, edit))                  // copied lines as they were
	put("p/own.jsonl", begins(own)+own.says(at(200), "or this")+own.answer(at(203), "d", "m", 2, edit))                  // copied lines as its own
	put("p/late.jsonl", begins(log{"gone", c.c.home + "/shop"}))                                                         // made up below: of a session without a file
	put("p/later.jsonl", log{"gone", c.c.home}.says(at(0), "x")+log{"gone", c.c.home}.answer(at(2), "g", "m", 1, words)) // less of the same
	for range 2 {                                                                                                        // the second time nothing is new
		all := read()
		is(t, "one", told(all["one"].Days), "2 said, 2 answers, 2/10/20/200 tokens, tools map[Bash:1], 3s")
		is(t, "fork", told(all["fork"].Days), "1 said, 1 answers, 1/1/10/100 tokens, tools map[Edit:1], 1s")
		is(t, "own", told(all["own"].Days), "1 said, 1 answers, 1/2/10/100 tokens, tools map[Edit:1], 3s")
		is(t, "of a lost session", told(all["late"].Days), "2 said, 2 answers, 2/10/20/200 tokens, tools map[Bash:1], 3s")
		if _, twice := all["later"]; twice {
			t.Error("a lost session counts twice")
		}
		if all["fork"].Workspace != "other" {
			t.Errorf("the fork is in %s", all["fork"].Workspace)
		}
	}
	put("p/own.jsonl", own.answer(at(204), "e", "m", 2, words))
	is(t, "a grown fork", told(read()["own"].Days), "1 said, 2 answers, 2/4/20/200 tokens, tools map[Edit:1], 4s")
}

func TestCountHelpers(t *testing.T) {
	c, put, read := counting(t)
	w := log{"one", c.c.home + "/shop"}
	helper := w.says(noon, "look for it") + w.answer(noon.Add(time.Second), "h", "small", 3, bash)
	put("p/one.jsonl", w.says(noon, "hello")+w.answer(noon.Add(time.Second), "a", "m", 5, words))
	put("p/one/subagents/agent-1.jsonl", helper)
	put("p/one/subagents/workflows/wf_1/agent-2.jsonl", w.answer(noon, "i", "small", 4, words))
	put("p/two/subagents/agent-1.jsonl", helper) // copied with a fork
	all := read()
	s := all["one"]
	is(t, "the session", told(s.Days), "1 said, 1 answers, 1/5/10/100 tokens, tools map[], 1s")
	is(t, "its sub-agents", told(s.HelperDays), "0 said, 2 answers, 2/7/20/200 tokens, tools map[Bash:1], 1s")
	if s.Helpers != 2 || len(all) != 1 {
		t.Errorf("%d sub-agents, %d sessions", s.Helpers, len(all))
	}
}

func TestCountLeavesOut(t *testing.T) {
	c, put, read := counting(t)
	for id, dir := range map[string]string{"temp": "/tmp/x", "helper": c.c.home + "/shop", "mine": c.c.home + "/shop"} {
		put("p/"+id+".jsonl", log{id, dir}.answer(noon, id, "m", 1, words))
	}
	put("p/helper.jsonl", `{"type":"custom-title","customTitle":"ask-shalom-cli-7"}`+"\n")
	if all := read(); len(all) != 1 || all["mine"].Name != "session mine" {
		t.Errorf("%v", all)
	}
	b, err := os.ReadFile(c.c.counts.path)
	if err != nil || strings.Contains(string(b), "made up") {
		t.Errorf("words are kept: %v", err)
	}
	// Stopped half way it says so, and goes on the next time.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	put("p/new.jsonl", log{"new", c.c.home}.answer(noon, "n", "m", 1, words))
	if _, err := c.Stats(ctx, nil); err == nil {
		t.Error("stopped, and no error")
	}
	if len(read()) != 2 {
		t.Error("the new one is missing")
	}
}
