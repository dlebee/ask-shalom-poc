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
