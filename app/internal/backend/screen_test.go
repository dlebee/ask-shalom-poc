package backend

import (
	"slices"
	"testing"
)

// TestSetScreen: what the user asks Shalom to open or close reaches the window.
func TestSetScreen(t *testing.T) {
	st, err := openStore(t.TempDir() + "/settings.json")
	if err != nil {
		t.Fatal(err)
	}
	var got []any
	b := &Backend{st: st, fl: &fleet{seen: []AgentView{{Target: "this-mac", Name: "this-mac", Sessions: []SessionView{{Name: "Vault"}, {Name: "Blue header"}}}}}, emit: func(name string, data any) {
		if name == EventOpen || name == EventScreen {
			got = append(got, data)
		}
	}}
	if err := b.setScreen("open_panel"); err == nil {
		t.Fatal("opened, but which one?")
	}
	p := PaneRef{Target: "this-mac", Agent: "this-mac", Session: "Vault"}
	b.SetCurrent(p)
	for _, a := range []string{"open_panel", "close_panel", "3d_on"} {
		if err := b.setScreen(a); err != nil {
			t.Fatal(err)
		}
	}
	b.asked = "Open the side panel for the blue header."
	if err := b.setScreen("open_panel"); err != nil {
		t.Fatal(err)
	}
	p2 := p
	p2.Session = "Blue header"
	if !slices.Equal(got, []any{p, "close_panel", "3d_on", p2}) || *b.Current() != p2 {
		t.Fatal(got)
	}
}
