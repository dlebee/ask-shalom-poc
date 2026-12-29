package ollama

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

func TestAddress(t *testing.T) {
	t.Cleanup(func() { _ = Use("") })
	t.Setenv("OLLAMA_HOST", "")
	for in, want := range map[string]string{
		"": "http://127.0.0.1:11434", "spark.local": "http://spark.local:11434", " 10.0.0.5:9000/ ": "http://10.0.0.5:9000", "https://spark.example": "https://spark.example",
	} {
		if err := Use(in); err != nil || Server() != want {
			t.Errorf("%q: %s %v", in, Server(), err)
		}
	}
	if Where() == "" && Server() != "http://127.0.0.1:11434" {
		t.Error(Server())
	}
	for _, in := range []string{"ftp://x", "http://", "http://me:secret@x"} {
		if Use(in) == nil {
			t.Error(in)
		}
	}
	_ = Use("")
	if Where() != "" {
		t.Error(Where())
	}
}

// The warm-up is two requests that part right after the instructions, on whatever server is set by then.
func TestWarm(t *testing.T) {
	got := make(chan request, 3)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q request
		_ = json.NewDecoder(r.Body).Decode(&q)
		got <- q
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"Hi"}}`))
	}))
	defer s.Close()
	m := New("")
	if err := Use(s.URL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Use("") })
	m.Warm("Rules", []shalom.Tool{{Name: "a"}})
	var q [2]request
	for i := range q {
		select {
		case q[i] = <-got:
		case <-time.After(5 * time.Second):
			t.Fatal("no request")
		}
		if q[i].Messages[0].Content != "Rules" || len(q[i].Tools) != 1 || q[i].Options["num_predict"] != 1.0 {
			t.Errorf("%+v", q[i])
		}
	}
	if q[0].Messages[1].Role != "user" || q[1].Messages[1].Role != "system" {
		t.Error("they don't part right after the instructions")
	}
}
