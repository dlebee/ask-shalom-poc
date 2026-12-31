package desktop

import (
	"strings"
	"testing"
)

func TestShow(t *testing.T) {
	var got string
	d := Desktop{
		Open: func() []App {
			return []App{{"3D Virtual Office", "/o"}, {"Google Chrome", "/c"}, {"Ask Shalom", "/s"}, {"Claude", "/cl"}, {"Visual Studio Code", "/v"}, {"Terminal", "/t"}, {"Code Notes", "/n"}}
		},
		Installed: func() []App { return []App{{"Calculator", "/calc"}, {"Google Chrome", "/c"}} },
		Front:     func(a App) error { got = a.Path; return nil },
	}
	for said, want := range map[string]string{"the office software": "/o", "3D virtual office": "/o", "Chrome": "/c", "ask shalom": "/s", "AskShalom": "/s", "claude": "/cl", "visual studio": "/v", "the terminal app": "/t"} {
		if got = ""; true {
			if _, err := d.Show(said, false); err != nil || got != want {
				t.Errorf("%s: %q %v", said, got, err)
			}
		}
	}
	got = ""
	for said, want := range map[string]string{"code": "could be Code Notes, Visual Studio Code", "calculator": "isn't open", "photoshop": "Open now: 3D Virtual Office, Ask Shalom", " ": "say which"} {
		if _, err := d.Show(said, false); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", said, err)
		}
	}
	if got != "" {
		t.Error("opened", got)
	}
	if n, err := d.Show("calculator", true); err != nil || n != "Calculator" || got != "/calc" {
		t.Error(n, err, got)
	}
}

// TestHere only looks.
func TestHere(t *testing.T) {
	d := This()
	if len(best(d.Installed(), "finder")) == 0 && len(d.Installed()) > 0 {
		t.Error("no Finder")
	}
	t.Log(len(d.Open()), "open,", len(d.Installed()), "installed")
}
