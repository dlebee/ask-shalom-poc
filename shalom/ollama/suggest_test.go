package ollama

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/session"
)

var talk = []session.Message{
	{Role: session.RoleYou, Text: "older"}, {Role: session.RoleAgent, Text: "old answer"},
	{Role: session.RoleYou, Text: "write the docs for setup"}, {Role: session.RoleTool, Text: "Write docs/setup.md"},
	{Role: session.RoleAgent, Text: "Drafted docs/setup.md. I left out Windows because I couldn't test it. Should I push it?"},
}

func TestSuggest(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Messages []msg }
		_ = json.NewDecoder(r.Body).Decode(&in)
		got = in.Messages[1].Content
		answer, _ := json.Marshal(map[string]any{"status": " Drafted,  not pushed ", "replies": []string{"Push it", "push it", "/clear", "!rm -rf x", "Not yet"}})
		_ = json.NewEncoder(w).Encode(map[string]any{"message": msg{Role: "assistant", Content: string(answer)}})
	}))
	defer srv.Close()
	defer func() { _ = Use("") }()
	if err := Use(srv.URL); err != nil {
		t.Fatal(err)
	}
	s, err := New("").Suggest(t.Context(), talk)
	if err != nil || s.Status != "Drafted, not pushed" || !slices.Equal(s.Replies, []string{"Push it", "Not yet"}) {
		t.Fatalf("%+v %v", s, err)
	}
	if strings.Contains(got, "old") || strings.Contains(got, "Write docs/setup.md") || !strings.Contains(got, "Should I push it?") {
		t.Fatal(got)
	}
	got = ""
	if s, err := New("").Suggest(t.Context(), talk[:3]); err != nil || len(s.Replies) > 0 || got != "" {
		t.Fatal("asked with nothing answered yet", s, err)
	}
}

// LOCAL_SUGGEST=1 asks the real model on this machine.
func TestSuggestForReal(t *testing.T) {
	if os.Getenv("LOCAL_SUGGEST") == "" {
		t.Skip("LOCAL_SUGGEST=1")
	}
	s, err := New("").Suggest(t.Context(), talk)
	if err != nil || len(s.Replies) < 2 {
		t.Fatal(s, err)
	}
	t.Logf("%+v", s)
}
