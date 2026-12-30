package backend_test

import (
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/app/internal/fake"
)

func TestSnooze(t *testing.T) {
	w, v := fake.Wiring(true), &voice{}
	w.Voice = v
	var away atomic.Bool
	w.Elsewhere = func(bool) bool { return away.Load() }
	at := filepath.Join(t.TempDir(), "settings.json")
	b, err := backend.New(w, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddTarget(backend.ConfigFile{Path: "fake", Platform: "kevaso"}, "personal"); err != nil {
		t.Fatal(err)
	}
	asks, docs := *ref(t, b, "reviewer", "pr-12"), *ref(t, b, "builder", "docs")
	get := func(p backend.PaneRef) (v backend.SessionView) {
		for _, a := range b.Agents() {
			for _, s := range a.Sessions {
				if a.Name == p.Agent && s.Name == p.Session {
					v = s
				}
			}
		}
		return v
	}
	if err := b.Snooze(docs, time.Now().Add(-time.Minute).UnixMilli()); err == nil {
		t.Fatal("until a time that is over")
	}
	soon := time.Now().Add(5 * time.Minute).UnixMilli()
	for _, p := range []backend.PaneRef{asks, docs} { // also one that asks something right now
		if err := b.Snooze(p, soon); err != nil || get(p).Snoozed != soon {
			t.Fatal(err, get(p))
		}
	}
	b.Watch(t.Context())
	time.Sleep(200 * time.Millisecond)
	b.Later(16 * time.Minute) // nothing is left to remind of
	time.Sleep(2500 * time.Millisecond)
	if n := len(v.all()); n != 0 {
		t.Fatal(v.all())
	}
	if err := b.SendDirect(docs, "go on"); err != nil || get(docs).Snoozed != 0 { // taken up again
		t.Fatal(err, get(docs))
	}
	away.Store(true)
	b.Over(asks)
	time.Sleep(2500 * time.Millisecond)
	for _, s := range v.all() {
		if strings.Contains(s, "snooze") {
			t.Fatal("told to an empty room")
		}
	}
	away.Store(false)
	told := func() (n int) {
		for _, s := range v.all() {
			if strings.Contains(s, "pr-12") && strings.Contains(s, "back from its snooze. It needs you") || strings.Contains(s, "reviewer is back from its snooze. It needs you") {
				n++
			}
		}
		return n
	}
	for end := time.Now().Add(6 * time.Second); told() == 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(v.all())
		}
	}
	time.Sleep(2500 * time.Millisecond)
	if told() != 1 || get(asks).Snoozed != 0 {
		t.Fatal(v.all())
	}
	if err := b.Snooze(asks, soon); err != nil {
		t.Fatal(err)
	}
	if err := b.AnswerSession(asks, false); err != nil || get(asks).Snoozed != 0 {
		t.Fatal(err, get(asks))
	}
	if says, err := b.Manage(docs, "snooze"); err != nil || !strings.Contains(says, "for 15 minutes") {
		t.Fatal(says, err)
	}
	if err := b.Snooze(docs, 0); err != nil || get(docs).Snoozed != 0 {
		t.Fatal(err)
	}
}
