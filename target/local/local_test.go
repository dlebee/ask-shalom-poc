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
