package claude

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

func TestSetPane(t *testing.T) {
	c, list, home := machine(t)
	c.c.done = filepath.Join(home, "shalom", "handled.json")
	*list = []listed{{home, "Docs", "abcd-1", 5, "busy", 9}}
	is := func() session.Session {
		t.Helper()
		c.c.at = time.Time{}
		ss, err := c.List(t.Context())
		if err != nil || len(ss) != 1 {
			t.Fatal(ss, err)
		}
		return ss[0]
	}
	p := 3
	if err := c.SetPane(t.Context(), "abcd-1", session.PaneNews{Note: "Moving", Percent: &p, Count: &session.Count{Done: 17, Total: 540}}); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(home, "p.html")
	_ = os.WriteFile(page, []byte("x"), 0o600)
	if err := c.SetPane(t.Context(), "abcd-1", session.PaneNews{Page: &page}); err != nil {
		t.Fatal(err)
	}
	if s := is(); s.Note != "Moving" || s.Count == nil || s.Count.Done != 17 || s.Page == nil || s.Page.Path != page || s.Page.Version == "" {
		t.Fatalf("%+v", s)
	}
	none := ""
	_ = c.SetPane(t.Context(), "abcd-1", session.PaneNews{Page: &none})
	_ = c.SetPane(t.Context(), "abcd-1", session.PaneNews{})
	if s := is(); s.Note != "" || s.Page != nil || s.Progress != nil {
		t.Fatalf("%+v", s)
	}
	for _, id := range []string{"", "other"} {
		if c.SetPane(t.Context(), id, session.PaneNews{Note: "x"}) == nil {
			t.Errorf("took one of %q", id)
		}
	}
}
