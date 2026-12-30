package door

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPane(t *testing.T) {
	dir, err := os.MkdirTemp("", "door") // a socket's path has to be short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	var problems bytes.Buffer
	if code := Pane(dir, []string{"Reading"}, &problems); code != 1 || !strings.Contains(problems.String(), "Go on without it") {
		t.Fatal(code, problems.String())
	}
	got := make(chan Ask, 1)
	c, err := Open(dir, "/nowhere/app", func(a Ask, say func(Said) error) {
		s := Said{Over: true}
		if a.Pane.Note == "no" {
			s.Error = "not here"
		}
		got <- a
		_ = say(s)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	t.Setenv("CLAUDE_CODE_SESSION_ID", "abcd-1")
	page := filepath.Join(dir, "p.html")
	_ = os.WriteFile(page, []byte("<b>hi</b>"), 0o600)
	for _, x := range []struct {
		args              []string
		note              string
		percent, done, of int
		page              string
	}{
		{[]string{" Moving  the orders", "17/540"}, "Moving the orders", 3, 17, 540, ""},
		{[]string{"Testing", "60%"}, "Testing", 60, 0, 0, ""},
		{[]string{"Testing"}, "Testing", -1, 0, 0, ""},
		{[]string{"--page", page}, "", -1, 0, 0, page},
	} {
		if code := Pane(dir, x.args, &problems); code != 0 {
			t.Fatal(x.args, problems.String())
		}
		a := <-got
		p := a.Pane
		if a.ID != "abcd-1" || p.Note != x.note || (p.Percent == nil) != (x.percent < 0) || p.Percent != nil && *p.Percent != x.percent ||
			(p.Count == nil) != (x.of == 0) || p.Count != nil && (p.Count.Done != x.done || p.Count.Total != x.of) || (p.Page == nil) != (x.page == "") || p.Page != nil && *p.Page != x.page {
			t.Errorf("%v: %+v", x.args, p)
		}
	}
	if code := Pane(dir, []string{"no"}, &problems); code != 1 || !strings.Contains(problems.String(), "not here") {
		t.Fatal(code, problems.String())
	}
	for _, bad := range [][]string{nil, {"a", "b", "c"}, {"a", "101"}, {"a", "9/3"}, {"a", "x/y"}, {"--page"}, {"--page", dir + "/none.html"}, {"--page", "/etc/hosts"}} {
		if code := Pane(dir, bad, &problems); code != 2 {
			t.Errorf("took %v", bad)
		}
	}
}
