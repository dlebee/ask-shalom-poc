package backend_test

import (
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/session"
)

// What the menu of a session does, asked of Shalom.
func TestManage(t *testing.T) {
	b, _, _ := setup(t)
	if _, err := b.AddComputer(); err != nil {
		t.Fatal(err)
	}
	do := func(name, act, says, fails string) {
		t.Helper()
		p := *ref(t, b, "this-mac", name)
		got, err := b.Manage(p, act)
		if fails != "" && (err == nil || !strings.Contains(err.Error(), fails)) || fails == "" && (err != nil || !strings.Contains(got, says)) {
			t.Fatalf("%s %s: %q %v", act, name, got, err)
		}
	}
	get := func(name string) (v backend.SessionView) {
		for _, a := range b.Agents() {
			for _, s := range a.Sessions {
				if a.Computer && s.Name == name {
					v = s
				}
			}
		}
		return v
	}
	told := func(what string) {
		t.Helper()
		for range 80 {
			for _, e := range b.Chat() {
				if strings.Contains(e.Text, what) {
					return
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("Shalom never said %q", what)
	}
	do("Nothing", "done", "", "no session")
	do("Storefront redesign", "take_over", "", "still at work")
	do("Compare two payment libraries", "take_over", "", "older version")
	do("Holiday photos", "take_over", "", "isn't open anywhere")
	do("Checkout fix, take two", "take_over", "with me already", "")
	do("Checkout bug", "archive", "", "were started from")
	do("Holiday photos", "done", "Done with", "")
	if !get("Holiday photos").Done {
		t.Fatal("not done")
	}
	do("Holiday photos", "not_done", "active again", "")

	// All: only what can be taken over now is asked for, and one question at a time.
	do("all", "take_over", "take over Checkout bug. Say yes there. Still at work", "")
	do("all", "take_over", "", "still asking")
	told("Now with me: Checkout bug.")
	if get("Checkout bug").Handover != session.HandedOver {
		t.Fatal("not taken over")
	}
	do("checkout bug", "give_back", "Claude's again", "")
	do("all", "give_back", "Claude's again: Checkout fix, take two.", "")
	do("all", "give_back", "none of Claude's", "")
	if _, err := b.Manage(*ref(t, b, b.Agents()[0].Name, "x"), "take_over"); b.Agents()[0].Computer == (err != nil && strings.Contains(err.Error(), "mine already")) {
		t.Fatal(err)
	}
	if says, err := b.Manage(backend.PaneRef{Session: "all"}, "give_back"); err != nil || !strings.Contains(says, "none of Claude's") { // no agent: the computer
		t.Fatal(says, err)
	}
	if says, err := b.Answered(t.Context(), *ref(t, b, "this-mac", "Checkout bug"), "Give this session back to Claude", false); err != nil || !strings.Contains(says, "isn't mine") {
		t.Fatal(says, err)
	}
	do("Tax letters", "archive", "Archiving", "")
	told("Tax letters is archived.")
}

// The current session is the one written to or asked about last, or picked, not one that is only looked at.
func TestCurrent(t *testing.T) {
	b, _, _ := setup(t)
	if _, err := b.AddComputer(); err != nil {
		t.Fatal(err)
	}
	bug, photos := *ref(t, b, "this-mac", "Checkout bug"), *ref(t, b, "this-mac", "Holiday photos")
	if b.Current() != nil {
		t.Fatal(b.Current())
	}
	b.SetFocus(bug)
	if b.SetFocus(photos); *b.Current() != bug {
		t.Fatal(b.Current())
	}
	if err := b.SetDone(bug, true); err != nil {
		t.Fatal(err)
	}
	to, err := b.Rename(bug, "Checkout, blue")
	if err != nil || to.Session != "Checkout, blue" || *b.Current() != to {
		t.Fatal(to, err, b.Current())
	}
	for _, a := range b.Agents() {
		for _, s := range a.Sessions {
			if s.Name == to.Session && !s.Done {
				t.Fatal("no longer done")
			}
		}
	}
	docs := *ref(t, b, "this-mac", "Storefront redesign")
	if err := b.SendDirect(docs, "hi"); err != nil || *b.Current() != docs {
		t.Fatal(err, b.Current())
	}
	if err := b.SendLater(to, "hi"); err != nil || *b.Current() != to {
		t.Fatal(err, b.Current())
	}
	b.SetCurrent(backend.PaneRef{})
	if err := b.SendDirect(docs, "hi"); err != nil {
		t.Fatal(err)
	}
	if b.SetFocus(photos); b.Current().Session != "" {
		t.Fatal("picked by itself", b.Current())
	}
}

// One that the user asked Shalom about by name, or had it take over, is the one they go on with.
func TestTurnedTo(t *testing.T) {
	b, _, _ := setup(t)
	if _, err := b.AddComputer(); err != nil {
		t.Fatal(err)
	}
	b.Agents()
	if _, err := b.Send("ask builder to tidy the docs"); err != nil || b.Current() == nil || b.Current().Agent != "builder" {
		t.Fatal(err, b.Current())
	}
	if _, err := b.Send("is anything waiting on me?"); err != nil || b.Current().Agent == "builder" { // it looks at one
		t.Fatal(err, b.Current())
	}
	away, photos := *ref(t, b, "this-mac", "Tax letters"), *ref(t, b, "this-mac", "Holiday photos")
	if _, _ = b.Manage(away, "archive"); *b.Current() == away { // it goes on in the background
		t.Fatal("goes on with one that is put away")
	}
	if _, _ = b.Manage(photos, "not_done"); *b.Current() != photos {
		t.Fatal(b.Current())
	}
}

func TestNamed(t *testing.T) {
	b, _, _ := setup(t)
	if _, err := b.AddComputer(); err != nil {
		t.Fatal(err)
	}
	b.Agents()
	for text, want := range map[string]string{
		"What is the Checkout bug session doing?":        "Checkout bug",
		"how's the storefrunt redesign going":            "Storefront redesign",
		"And in checkout fix take two?":                  "Checkout fix, take two",
		"Is the docs session done?":                      "docs",
		"Are the docs up to date?":                       "",
		"Compare Checkout bug and Holiday photos":        "",
		"Is everyone at work?":                           "",
		"Did the checkout go through, or is there a bug": "",
	} {
		if got := b.Named(text); got != want {
			t.Errorf("%q is %q, want %q", text, got, want)
		}
	}
	// Answered without looking at it, it is still what the user goes on about.
	if _, err := b.Send("What is going on in Holiday photos?"); err != nil || b.Current() == nil || b.Current().Session != "Holiday photos" {
		t.Fatal(err, b.Current())
	}
}
