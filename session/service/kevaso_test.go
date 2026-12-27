package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

// The Kevaso output pushes what changed, at most 3 panes a push, with Kevaso's headers, and says
// once that a stopped session is gone.
func TestKevasoPush(t *testing.T) {
	var mu sync.Mutex
	var got [][]kevasoPane
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/panes" || r.Header.Get("Kevaso-Local") != "1" || r.Header.Get("Kevaso-Token") != "openshell:x" {
			t.Errorf("bad push: %s %v", r.URL.Path, r.Header)
		}
		var b struct{ Panes []kevasoPane }
		_ = json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		got = append(got, b.Panes)
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	k := &Kevaso{BaseURL: srv.URL, Token: "openshell:x", Client: srv.Client()}
	ctx := context.Background()
	four := []session.Pane{{Name: "a", State: "idle"}, {Name: "b", State: "idle"}, {Name: "c", State: "idle"}, {Name: "d", State: "idle"}}
	push := func(p []session.Pane) {
		time.Sleep(350 * time.Millisecond)
		if err := k.Publish(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	push(four)
	push(four) // the fourth pane
	push(four) // nothing changed: no push
	four[0].State = "running"
	push(four[:2]) // a changed, c and d gone
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 3 || len(got[0]) != 3 || len(got[1]) != 1 || got[1][0].Pane != "d" {
		t.Fatalf("pushes: %+v", got)
	}
	if got[2][0].Pane != "a" || got[2][0].State != "running" || len(got[2]) != 3 {
		t.Fatalf("third push: %+v", got[2])
	}
	for _, p := range got[2][1:] {
		if p.State != "done" || p.Message != "session stopped" {
			t.Fatalf("gone pane: %+v", p)
		}
	}
}
