package grok

import (
	"strings"
	"testing"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
)

// Real screens of grok 2.0.25, blank lines dropped.
const (
	menu = `                    Choose a sign-in method
   ▶ Sign in with Grok Build
     For Cursor and unified accounts, and work SSO
     Sign in with Grok
    Select ↑/↓ | Continue Enter | Continue signed out Esc | Quit Ctrl+q`
	link = `          Sign in with your Grok Build account in your browser.
                        Waiting for approval…
                 Browser didn't open? Use this link:
          https://cursor.com/api/auth/login?redirect_uri=x
    Back Esc | Quit Ctrl+q`
	running = `  ❯ download the page                                      1:28 AM
   ⠸ Waiting for response… 7.9s                           8.0s [stop]
  │ ❯                                                               │
  Shift+Tab:mode  │  Ctrl+c:cancel  │  Ctrl+x:shortcuts     [unified]`
	command = `   ◆ Running curl -s http://example.com -o out.html 8.8s     13s [stop]
  ┃
  ┃  ›  Allow ` + "`curl`" + `?
  ┃  │ curl -s http://example.com -o out.html
  ┃  ←/→ widen/narrow scope · e edit pattern
  ┃
  ┃  1 (○) Always allow: curl -s
  ┃  3 (●) Yes, proceed
  ┃  4 (○) No, reject (type to add feedback)
  ┃  5 (○) Never allow: curl -s
  ┃    (○) Yes, and don't ask again for anything (always-approve mode)
  ┃
  1/5:select  │  Tab:next option  │  Ctrl+c:cancel  │  Esc:scrollback    [unified]`
	edit = `   ◆ Running Write 9.0s                                    13s [stop]
  ┃  ›  Allow Edit to /home/agent/w-e/note.md?
  ┃
  ┃  2 (○) Yes, allow edits in w-e/ and memory for this session
  ┃  3 (●) Yes
  ┃  4 (○) No, reject (type to add feedback)
  ┃    (○) Yes, and don't ask again for anything (always-approve mode)
  2/4:select  │  Tab:next option  │  Ctrl+c:cancel  │  Esc:scrollback    [unified]`
	done = `     ◆ Ran curl -s http://example.com -o out.html
     Done. The page is saved.
     Worked for 8.6s
  │ ❯ Done. The page is saved.                                       │
  Tab/→:accept suggestion  │  Shift+Tab:mode  │  Ctrl+x:shortcuts     [unified]`
)

func TestScreens(t *testing.T) {
	for _, c := range []struct {
		name, screen string
		state        v1.SessionState
		ask          string
		yes, no      string // "" = refused
	}{
		{"menu", menu, v1.SessionNeedsYou, "sign in: this agent is not signed in to Grok Build; sign in from the app", "", ""},
		{"link", link, v1.SessionNeedsYou, "sign in: this agent is not signed in to Grok Build; sign in from the app", "", ""},
		{"running", running, v1.SessionRunning, "", "", ""},
		{"command", command, v1.SessionNeedsYou, "Allow `curl`? · curl -s http://example.com -o out.html", "3", "4"},
		{"edit", edit, v1.SessionNeedsYou, "Allow Edit to /home/agent/w-e/note.md?", "3", "4"},
		{"done", done, v1.SessionIdle, "", "", ""},
	} {
		s := append(strings.Split(c.screen, "\n"), "", "")
		if st, ask := (Program{}).State(s); st != c.state || ask != c.ask {
			t.Errorf("%s: state %s %q", c.name, st, ask)
		}
		for approve, want := range map[bool]string{true: c.yes, false: c.no} {
			got, err := (Program{}).Answer(s, approve)
			if got != want || (want == "") != (err != nil) {
				t.Errorf("%s: answer %v = %q, %v; want %q", c.name, approve, got, err, want)
			}
		}
	}
}

// Signed in, Grok can draw a sidebar next to all of this.
func TestSidebar(t *testing.T) {
	side := func(screen string) []string {
		var out []string
		for _, l := range append(strings.Split(screen, "\n"), make([]string, 12)...) {
			out = append(out, "  ◇ Some other session            1mo  │"+l)
		}
		return out
	}
	for screen, want := range map[string]v1.SessionState{running: v1.SessionRunning, command: v1.SessionNeedsYou, edit: v1.SessionNeedsYou, done: v1.SessionIdle} {
		st, ask := (Program{}).State(side(screen))
		if _, plain := (Program{}).State(strings.Split(screen, "\n")); st != want || ask != plain {
			t.Errorf("%s %q, want %s %q", st, ask, want, plain)
		}
	}
	if k, err := (Program{}).Answer(side(command), true); k != "3" || err != nil {
		t.Errorf("%q %v", k, err)
	}
}

func TestContextUse(t *testing.T) {
	for l, want := range map[string][2]int{
		"  [Sidebar] ~/work            19k / 256k │ [Dashboard]": {19000, 256000},
		"  ~/w                      0 / 32k │ [Dashboard]":       {0, 32000},
		"  ~/w                      1.2M / 2M":                   {1200000, 2000000},
		"  ~/a/b":                                                {0, 0},
	} {
		if u, m := (Program{}).ContextUse([]string{"", l}, ""); u != want[0] || m != want[1] {
			t.Errorf("%q: %d %d", l, u, m)
		}
	}
}
