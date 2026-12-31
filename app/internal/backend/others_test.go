package backend_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/app/internal/door"
	"github.com/dlebee/ask-shalom-poc/app/internal/fake"
	"github.com/dlebee/ask-shalom-poc/target/local"
)

// A session of this computer writes to another one, and gets its answer.
func TestAsksAnotherSession(t *testing.T) {
	t.Setenv("ASK_SHALOM_SESSION", "Storefront redesign")
	backend.SetOtherLook(50 * time.Millisecond)
	b, err := backend.New(fake.Wiring(true), filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddComputer(); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp("/tmp", "door") // a socket's path has to be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	b.OpenDoor(dir, func() {})
	var out, bad bytes.Buffer
	if code := door.Others(dir, &out, &bad); code != 0 || !strings.Contains(out.String(), "this-mac/Checkout bug · ") || strings.Contains(out.String(), "Storefront redesign") {
		t.Fatalf("%d %s %s", code, out.String(), bad.String())
	}
	ask := func(name string) (int, string, string) {
		out.Reset()
		bad.Reset()
		code := door.AskOther(dir, []string{name, "-"}, strings.NewReader("Which port do you use?"), &out, &bad)
		return code, out.String(), bad.String()
	}
	for name, want := range map[string]string{"No such": "no other session", "Storefront redesign": "no other session", "Trip planning": "waiting for an answer of the user"} {
		if code, _, bad := ask(name); code != 1 || !strings.Contains(bad, want) {
			t.Errorf("%s: %d %s", name, code, bad)
		}
	}
	code, answer, problem := ask("checkout bug")
	if code != 0 || strings.TrimSpace(answer) == "" {
		t.Fatalf("%d %q %s", code, answer, problem)
	}
	found := false
	for _, m := range b.Conversation(backend.PaneRef{Target: local.Name, Namespace: local.Namespace, Agent: local.Name, Session: "Checkout bug"}).Messages {
		found = found || strings.Contains(m.Text, "“Storefront redesign”") && strings.Contains(m.Text, "The user didn't write it") && strings.Contains(m.Text, "Which port do you use?")
	}
	if !found {
		t.Error("it wasn't told who wrote")
	}
}
