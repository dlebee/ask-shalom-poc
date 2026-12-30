package local

import (
	"testing"

	"github.com/dlebee/ask-shalom-poc/target"
)

func TestNotForAComputer(t *testing.T) {
	tg, err := target.Open(t.Context(), Ref())
	if err != nil {
		t.Fatal(err)
	}
	ref := target.AgentRef{Namespace: Namespace, Name: Name}
	for _, err := range []error{tg.DeleteAgent(t.Context(), ref), tg.SetLogin(t.Context(), ref, "", nil)} {
		if err == nil {
			t.Fatal("done on the owner's own computer")
		}
	}
	if _, err := tg.Sessions(t.Context(), ref); err != nil {
		t.Fatal(err)
	}
	if _, err := tg.Sessions(t.Context(), target.AgentRef{Namespace: Namespace, Name: "other"}); err == nil {
		t.Fatal("another agent on this computer")
	}
}

func TestPrograms(t *testing.T) {
	ref, err := With(Ref(), "codex", true)
	if err != nil || ref.Context != "claude,codex" {
		t.Fatal(ref, err)
	}
	tg, err := target.Open(t.Context(), ref)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{Name, "chatgpt"} { // opening one starts nothing
		if _, err := tg.Sessions(t.Context(), target.AgentRef{Namespace: Namespace, Name: name}); err != nil {
			t.Error(err)
		}
	}
	if only, err := With(ref, "claude", false); err != nil || only.Context != "codex" {
		t.Error(only, err)
	}
	if back, err := With(ref, "codex", false); err != nil || back != Ref() {
		t.Error(back, err)
	}
	if _, err := With(Ref(), "claude", false); err == nil {
		t.Error("a computer with nothing on it")
	}
	if _, err := With(Ref(), "abacus", true); err == nil {
		t.Error("a program there isn't")
	}
}
