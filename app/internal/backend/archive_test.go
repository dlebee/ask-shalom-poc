package backend_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/app/internal/fake"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/target/local"
)

func TestArchive(t *testing.T) {
	w := fake.Wiring(true)
	at := filepath.Join(t.TempDir(), "settings.json")
	b, err := backend.New(w, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddComputer(); err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddTarget(backend.ConfigFile{Path: "~/.kevaso/config.yaml", Platform: "kevaso"}, "personal"); err != nil {
		t.Fatal(err)
	}
	is := func(b *backend.Backend, p backend.PaneRef) string {
		for _, a := range b.Agents() {
			for _, s := range a.Sessions {
				if a.Name == p.Agent && s.Name == p.Session {
					if s.Archived {
						return "here"
					}
					return "shown"
				}
			}
		}
		return "gone"
	}
	mac := backend.PaneRef{Target: local.Name, Namespace: local.Namespace, Agent: local.Name, Session: "Checkout bug"}
	docs := backend.PaneRef{Target: "personal", Namespace: "kevaso", Agent: "builder", Session: "docs"}
	for p, want := range map[backend.PaneRef]string{mac: "gone", docs: "here"} {
		id, err := b.Archive(p)
		if err != nil || (id == "") != (want == "here") || is(b, p) != want {
			t.Fatal(p, id, err, is(b, p))
		}
		if want == "here" { // still so after a restart
			again, err := backend.New(w, at)
			if err != nil || is(again, p) != want {
				t.Fatal(err, is(again, p))
			}
		}
		if err := b.Unarchive(p, id); err != nil || is(b, p) != "shown" {
			t.Fatal(p, err, is(b, p))
		}
	}
}

func TestDoneForNow(t *testing.T) {
	b, err := backend.New(fake.Wiring(true), filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddTarget(backend.ConfigFile{Path: "~/.kevaso/config.yaml", Platform: "kevaso"}, "personal"); err != nil {
		t.Fatal(err)
	}
	p := backend.PaneRef{Target: "personal", Namespace: "kevaso", Agent: "builder", Session: "docs"}
	is := func() bool {
		for _, a := range b.Agents() {
			for _, s := range a.Sessions {
				if a.Name == p.Agent && s.Name == p.Session {
					return s.Done
				}
			}
		}
		t.Fatal("gone")
		return false
	}
	for _, done := range []bool{true, false, true} {
		if err := b.SetDone(p, done); err != nil || is() != done {
			t.Fatal(done, err)
		}
	}
	if err := b.SendDirect(p, "one more thing"); err != nil {
		t.Fatal(err)
	}
	if is() {
		t.Fatal("something happened in it")
	}
	if err := b.SetDone(p, true); err == nil {
		t.Fatal("it is at work")
	}
}

// jobs is a model for the background; with Shalom's own it has to share nothing.
type jobs struct {
	shalom.Model
	asked *int
}

func (j jobs) JSON(_ context.Context, _, _ string, _ map[string]any, out any) error {
	*j.asked++
	return json.Unmarshal([]byte(`{"replies":["Push it"]}`), out)
}

func TestSuggest(t *testing.T) {
	w, asked := fake.Wiring(true), 0
	w.Background = func(session.ModelPick, session.ModelPick) (shalom.Model, error) {
		return jobs{asked: &asked}, nil
	}
	b, err := backend.New(w, filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddTarget(backend.ConfigFile{Path: "~/.kevaso/config.yaml", Platform: "kevaso"}, "personal"); err != nil {
		t.Fatal(err)
	}
	docs := backend.PaneRef{Target: "personal", Namespace: "kevaso", Agent: "builder", Session: "docs"}
	for range 2 {
		if s, err := b.Suggest(docs); err != nil || len(s.Replies) != 1 || asked != 1 {
			t.Fatal(s, err, asked)
		}
	}
	asks := backend.PaneRef{Target: "personal", Namespace: "kevaso", Agent: "reviewer", Session: "pr-12"}
	if s, _ := b.Suggest(asks); len(s.Replies) > 0 || asked != 1 {
		t.Fatal("a permission is answered where it is asked", s, asked)
	}
}
