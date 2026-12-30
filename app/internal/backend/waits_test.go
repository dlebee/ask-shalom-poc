package backend_test

import (
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/app/internal/fake"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
)

func of(b *backend.Backend, p backend.PaneRef) (s backend.SessionView) {
	for _, a := range b.Agents() {
		for _, x := range a.Sessions {
			if a.Target == p.Target && a.Name == p.Agent && x.Name == p.Session {
				return x
			}
		}
	}
	return s
}

func until(t *testing.T, what string, is func() bool) {
	t.Helper()
	for range 300 {
		if is() {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal(what)
}

// What finished is unseen until the user has it before them, and again after the next answer.
func TestUnseen(t *testing.T) {
	b, _, _ := setup(t)
	b.Watch(t.Context())
	p := *ref(t, b, "builder", "docs")
	if of(b, p).Unseen {
		t.Fatal("from before this was there")
	}
	for range 2 {
		if err := b.SendDirect(p, "fix the typo"); err != nil {
			t.Fatal(err)
		}
		until(t, "never unseen", func() bool { return of(b, p).Unseen })
		b.Seen(p)
		if of(b, p).Unseen {
			t.Fatal("still unseen")
		}
	}
	if err := b.SendDirect(p, "fix the typo"); err != nil {
		t.Fatal(err)
	}
	until(t, "never unseen", func() bool { return of(b, p).Unseen })
	if err := b.SetDone(p, true); err != nil || of(b, p).Unseen {
		t.Fatal("done with it", err)
	}
}

func TestReminder(t *testing.T) {
	w, v := fake.Wiring(true), &voice{}
	w.Voice = v
	var away atomic.Bool
	w.Elsewhere = func(bool) bool { return away.Load() }
	b, err := backend.New(w, filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddTarget(backend.ConfigFile{Path: "fake", Platform: "kevaso"}, "personal"); err != nil {
		t.Fatal(err)
	}
	if n := b.Info().Settings.Voice.Remind; n != 15 {
		t.Fatal(n)
	}
	away.Store(true)
	b.Watch(t.Context())
	time.Sleep(200 * time.Millisecond)
	chat := len(b.Chat())
	b.Later(16 * time.Minute)
	time.Sleep(2500 * time.Millisecond)
	if n := len(v.all()); n != 0 {
		t.Fatal("spoke to an empty room")
	}
	away.Store(false)
	first := v.wait(t, 1)
	if !strings.HasPrefix(first, "One session is waiting for you. reviewer, pr-12: ") && !strings.HasPrefix(first, "One session is waiting for you. reviewer: ") {
		t.Fatalf("%q", first)
	}
	b.Later(16 * time.Minute)
	if again := v.wait(t, 2); !strings.HasPrefix(again, "Still waiting for you: reviewer") || len(b.Chat()) != chat+1 {
		t.Fatalf("%q, %d in the chat", again, len(b.Chat())-chat)
	}
	if says, err := b.SetReminder(0); err != nil || !strings.Contains(says, "won't") {
		t.Fatal(says, err)
	}
	b.Later(time.Hour)
	time.Sleep(2500 * time.Millisecond)
	if n := len(v.all()); n != 2 {
		t.Fatal("it was told not to")
	}
}

func TestBackgroundModels(t *testing.T) {
	w := fake.Wiring(true)
	var got atomic.Value
	was := w.Background
	w.Background = func(p, s session.ModelPick) (shalom.Model, error) { got.Store(p.Model); return was(p, s) }
	b, err := backend.New(w, filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddTarget(backend.ConfigFile{Path: "fake", Platform: "kevaso"}, "personal"); err != nil {
		t.Fatal(err)
	}
	docs := *ref(t, b, "builder", "docs")
	pick := func(m string) session.ModelPick { return session.ModelPick{Model: m} }
	for _, c := range []struct {
		m    backend.BackgroundModels
		want string
	}{
		{backend.BackgroundModels{Model: pick("big")}, "big"},
		{backend.BackgroundModels{Model: pick("big"), Each: map[string]session.ModelPick{"replies": pick("tiny")}}, "tiny"},
		{backend.BackgroundModels{Model: pick("off")}, "none"},
	} {
		got.Store("none")
		if _, err := b.SetBackground(c.m); err != nil {
			t.Fatal(err)
		}
		if err := b.SendDirect(docs, "again"); err != nil { // so that it isn't the same answer
			t.Fatal(err)
		}
		until(t, "never done", func() bool { return of(b, docs).State == "idle" })
		if _, err := b.Suggest(docs); err != nil || got.Load() != c.want {
			t.Fatalf("%v, want %s (%v)", got.Load(), c.want, err)
		}
	}
	if _, err := b.SetBackground(backend.BackgroundModels{Each: map[string]session.ModelPick{"cook": {}}}); err == nil {
		t.Fatal("no such job")
	}
}

func TestBackgroundEvery(t *testing.T) {
	w := fake.Wiring(true)
	var read atomic.Int32
	was := w.Background
	w.Background = func(p, s session.ModelPick) (shalom.Model, error) { read.Add(1); return was(p, s) }
	b, err := backend.New(w, filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddTarget(backend.ConfigFile{Path: "fake", Platform: "kevaso"}, "personal"); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{-1, 3601} {
		if _, err := b.SetBackground(backend.BackgroundModels{Every: n}); err == nil {
			t.Fatal(n)
		}
	}
	if _, err := b.SetBackground(backend.BackgroundModels{Every: 3600}); err != nil {
		t.Fatal(err)
	}
	docs := *ref(t, b, "builder", "docs")
	b.Watch(t.Context())
	until(t, "no first round", func() bool { return read.Load() > 0 })
	time.Sleep(time.Second)
	first := read.Load()
	if err := b.SendDirect(docs, "again"); err != nil {
		t.Fatal(err)
	}
	until(t, "never done", func() bool { return of(b, docs).Unseen })
	time.Sleep(6 * time.Second)
	if n := read.Load(); n != first {
		t.Fatalf("read %d more within the hour", n-first)
	}
	if _, err := b.SetBackground(backend.BackgroundModels{}); err != nil {
		t.Fatal(err)
	}
	until(t, "not read as soon as it could", func() bool { return read.Load() > first })
}
