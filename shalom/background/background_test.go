package background

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/ollama"
)

var talk = []session.Message{
	{Role: session.RoleYou, Text: "older"}, {Role: session.RoleAgent, Text: "old answer"},
	{Role: session.RoleYou, Text: "write the docs for setup"}, {Role: session.RoleTool, Text: "Write docs/setup.md"},
	{Role: session.RoleAgent, Text: "Drafted docs/setup.md. I left out Windows because I couldn't test it. Should I push it?"},
}

func TestSuggest(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Messages []shalom.Message }
		_ = json.NewDecoder(r.Body).Decode(&in)
		got = in.Messages[1].Content
		answer, _ := json.Marshal(map[string]any{"status": " Drafted,  not pushed ", "replies": []string{"Push it", "push it", "/clear", "!rm -rf x", "Not yet"}})
		_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]any{"role": "assistant", "content": string(answer)}})
	}))
	defer srv.Close()
	defer func() { _ = ollama.Use("") }()
	if err := ollama.Use(srv.URL); err != nil {
		t.Fatal(err)
	}
	s, err := Suggest(t.Context(), ollama.New(""), talk)
	if err != nil || s.Status != "Drafted, not pushed" || !slices.Equal(s.Replies, []string{"Push it", "Not yet"}) {
		t.Fatalf("%+v %v", s, err)
	}
	if strings.Contains(got, "old") || strings.Contains(got, "Write docs/setup.md") || !strings.Contains(got, "Should I push it?") {
		t.Fatal(got)
	}
	got = ""
	if s, err := Suggest(t.Context(), ollama.New(""), talk[:3]); err != nil || len(s.Replies) > 0 || got != "" {
		t.Fatal("asked with nothing answered yet", s, err)
	}
}

// LOCAL_SUGGEST=1 asks the real model on this machine.
func TestSuggestForReal(t *testing.T) {
	if os.Getenv("LOCAL_SUGGEST") == "" {
		t.Skip("LOCAL_SUGGEST=1")
	}
	s, err := Suggest(t.Context(), ollama.New(""), talk)
	if err != nil || len(s.Replies) < 2 {
		t.Fatal(s, err)
	}
	t.Logf("%+v", s)
}

func TestAsks(t *testing.T) {
	for text, want := range map[string]string{
		"All done. Should I push it?":            "Should I push it?",
		"It's ready.\n\n**Want me to push it?**": "Want me to push it?",
		"Is it done? Yes, all of it.":            "",
		"Done.":                                  "",
	} {
		if got := Asks([]session.Message{{Role: session.RoleAgent, Text: text}}); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	if Asks(talk[:3]) != "" || Asks(nil) != "" {
		t.Error("nothing was answered yet")
	}
}

// plain is a model without schemas.
type plain struct {
	shalom.Model
	says string
}

func (p plain) Name() string { return "plain" }
func (p plain) Chat(context.Context, []shalom.Message, []shalom.Tool) (shalom.Message, error) {
	return shalom.Message{Content: p.says}, nil
}

func TestWaits(t *testing.T) {
	for says, want := range map[string]string{
		"```json\n{\"needs\": true, \"what\": \" Say  yes to the push \"}\n```": "Say yes to the push",
		`{"needs": true, "what": ""}`:                                           "It stopped and needs you.",
		`{"needs": false, "what": "nothing"}`:                                   "",
	} {
		if got, err := Waits(t.Context(), plain{says: says}, talk); err != nil || got != want {
			t.Errorf("%s: %q %v", says, got, err)
		}
	}
	if _, err := Waits(t.Context(), plain{says: "Sure!"}, talk); err == nil {
		t.Error("that was no answer")
	}
}

func TestWaitsForReal(t *testing.T) {
	if os.Getenv("LOCAL_SUGGEST") == "" {
		t.Skip("LOCAL_SUGGEST=1")
	}
	for text, want := range map[string]bool{
		"I can't reach the server without the VPN. Turn it on and tell me, then I go on with the deploy.": true,
		"Two ways: keep the old table, or migrate now. Which one do you want?":                            true,
		"Fixed the login bug, 38 tests pass, and it is pushed to main.":                                   false,
		"The build is running; I'll look at it once it is done.":                                          false,
	} {
		got, err := Waits(t.Context(), ollama.New(""), []session.Message{{Role: session.RoleYou, Text: "go on"}, {Role: session.RoleAgent, Text: text}})
		t.Logf("%q: %q", text, got)
		if err != nil || (got != "") != want {
			t.Errorf("want %v, %v", want, err)
		}
	}
}

func TestFollow(t *testing.T) {
	chat := func(printed string, plan *session.Plan) session.Chat {
		return session.Chat{Plan: plan, Printed: printed, Messages: []session.Message{
			{Role: session.RoleYou, Text: "an older thing, 3 of 9"}, {Role: session.RoleYou, Text: "migrate the users"},
			{Role: session.RoleAgent, Text: "On it."}, {Role: session.RoleTool, Text: "Bash: ./migrate --all"}}}
	}
	plan := &session.Plan{Done: 2, Total: 5, Now: "Migrate"}
	for _, c := range []struct {
		says, printed string
		plan          *session.Plan
		want          Progress
	}{
		{`{"text":" Migrating  users ","done":17,"total":540}`, "ok 17/540", plan, Progress{Text: "Migrating users", Done: 17, Total: 540}},
		{`{"text":"Migrating","done":1200,"total":54000}`, "1,200 of 54,000 rows", nil, Progress{Text: "Migrating", Done: 1200, Total: 54000}},
		{`{"text":"Migrating","done":45,"total":100}`, "... 45% done", nil, Progress{Text: "Migrating", Done: 45, Total: 100, Percent: true}},
		{`{"text":"Migrating","done":18,"total":540}`, "ok 17/540", nil, Progress{Text: "Migrating"}}, // nobody said 18
		{`{"text":"Migrating","done":3,"total":9}`, "", nil, Progress{Text: "Migrating"}},             // that was something else
		{`{"text":"Migrating","done":60,"total":17}`, "17 60", nil, Progress{Text: "Migrating"}},
		{`{"text":"Migrating","done":0,"total":0}`, "", plan, Progress{Text: "Migrating", Done: 2, Total: 5}},
	} {
		if got, err := Follow(t.Context(), plain{says: c.says}, chat(c.printed, c.plan)); err != nil || got != c.want {
			t.Errorf("%s: %+v %v", c.says, got, err)
		}
	}
	if got, err := Follow(t.Context(), plain{says: "?"}, session.Chat{}); err != nil || got.Text != "" {
		t.Error("nothing to read", got, err)
	}
}

func TestFollowForReal(t *testing.T) {
	if os.Getenv("LOCAL_SUGGEST") == "" {
		t.Skip("LOCAL_SUGGEST=1")
	}
	tool := func(s string) session.Message { return session.Message{Role: session.RoleTool, Text: s} }
	says := func(s string) session.Message { return session.Message{Role: session.RoleAgent, Text: s} }
	for _, c := range []struct {
		you         string
		since       []session.Message
		printed     string
		plan        *session.Plan
		done, total int
	}{
		{"migrate all users to the new table", []session.Message{says("Starting the migration."), tool("Bash: ./migrate --all | tail -3")}, "migrated 15/540\nmigrated 16/540\nmigrated 17/540", nil, 17, 540},
		{"patch every server", []session.Message{tool("Bash: ssh web-7 apt upgrade"), says("7 of 23 servers are patched. Next is web-8."), tool("Bash: ssh web-8 apt upgrade")}, "0 upgraded, 0 newly installed, 0 to remove and 12 not upgraded.", nil, 7, 23},
		{"why is the login slow?", []session.Message{tool("Read: src/auth/login.ts"), tool("Grep: createSession")}, "src/auth/session.ts:41: createSession(user)\nsrc/auth/session.ts:88: // v2.3.1, 2026-11-04", nil, 0, 0},
		{"download the model", []session.Message{tool("Bash: curl -O https://example.com/m.bin")}, " 38 4096M   38 1556M    0     0  21.4M      0  0:03:11\n45% done", nil, 45, 100},
		{"add dark mode and test it", []session.Message{says("The colours are in. Now the tests."), tool("Bash: npm test")}, "Tests: 212 passed, 212 total", &session.Plan{Done: 2, Total: 4, Now: "Run the tests"}, 0, 0},
		{"corrige les traductions", []session.Message{says("J'ai corrigé 30 fichiers sur 120."), tool("Edit: locales/fr/cart.json")}, "", nil, 30, 120},
		{"build the image", []session.Message{tool("Bash: docker build .")}, "#9 [4/11] RUN npm ci\n#10 [5/11] COPY . .", nil, 5, 11},
	} {
		began := time.Now()
		got, err := Follow(t.Context(), ollama.New(""), session.Chat{Plan: c.plan, Printed: c.printed, Messages: append([]session.Message{{Role: session.RoleYou, Text: c.you}}, c.since...)})
		t.Logf("%s: %+v in %s", c.you, got, time.Since(began).Round(10*time.Millisecond))
		if err != nil || c.total > 0 && (got.Done != c.done || got.Total != c.total) || c.total == 0 && c.plan == nil && got.Total != 0 {
			t.Errorf("want %d of %d, %v", c.done, c.total, err)
		}
	}
}
