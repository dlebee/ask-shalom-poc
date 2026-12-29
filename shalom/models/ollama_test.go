package models

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/shalom/ollama"
)

func TestOllamaElsewhere(t *testing.T) {
	t.Setenv("OLLAMA_HOST", "")
	t.Cleanup(func() { _ = ollama.Use("") })
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			_, _ = w.Write([]byte(`{"models":[{"name":"qwen-big"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"capabilities":["tools"],"model_info":{"qwen.context_length":65536}}`))
	}))
	if err := Ollama(t.Context(), s.URL, true); err != nil || ollama.Server() != s.URL {
		t.Fatal(err, ollama.Server())
	}
	if l := List(t.Context()); len(l) == 0 || l[0].ID != "ollama:qwen-big" {
		t.Fatal(l)
	}
	gone := httptest.NewServer(nil)
	gone.Close()
	if err := Ollama(t.Context(), gone.URL, true); err == nil || !strings.Contains(err.Error(), "OLLAMA_HOST=0.0.0.0") || ollama.Server() != s.URL {
		t.Fatal(err, ollama.Server())
	}
	s.Close()
	if err := Ollama(t.Context(), "", true); err != nil || ollama.Where() != "" {
		t.Fatal(err)
	}
}
