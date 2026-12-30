package acp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// With the real programs, in a folder that is thrown away: LOCAL_CURSOR=cursor-agent costs a few short turns;
// LOCAL_GROK=/path/of/grok only greets it, and starts nothing when it isn't signed in. What Cursor keeps of the
// conversation stays in its own list: the program can't delete one.
func TestCursorForReal(t *testing.T) {
	bin := os.Getenv("LOCAL_CURSOR")
	if bin == "" {
		t.Skip("LOCAL_CURSOR")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	answer := "reject_once"
	var u told
	open := func(trust bool) *Conn {
		c, err := Start(ctx, Options{Command: Cursor(bin, trust), Dir: dir, Update: u.add, Ask: func(_ context.Context, a Ask) string {
			t.Logf("asks: %s (%s)", a.Tool.Title, a.Tool.Text)
			for _, o := range a.Options {
				if o.Kind == answer {
					return o.ID
				}
			}
			return ""
		}})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := open(false)
	if _, _, err := c.New(ctx, dir); !errors.Is(err, ErrTrust) {
		t.Errorf("no trust: %v", err)
	}
	c.Stop()
	c = open(true)
	id, s, err := c.New(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v, model %s of %d", c.Can, s.Get("model").Value, len(s.Get("model").Choices))
	made := func() bool { _, err := os.Stat(filepath.Join(dir, "made.txt")); return err == nil }
	for _, a := range []string{"reject_once", "allow_once"} {
		answer = a
		why, err := c.Prompt(ctx, id, "Run exactly this shell command, once: touch made.txt . If it is refused, only say so.")
		if err != nil || why != Done || made() != (a == "allow_once") {
			t.Errorf("%s: %s %v made=%v", a, why, err, made())
		}
	}
	short, stop := context.WithCancel(ctx)
	defer stop()
	go func() { // as soon as it writes
		for before := len(u.text(Said)); short.Err() == nil && len(u.text(Said)) == before; {
			time.Sleep(10 * time.Millisecond)
		}
		stop()
	}()
	if why, err := c.Prompt(short, id, "Write the numbers 1 to 2000, each on its own line, no tools."); why != Cancelled {
		t.Errorf("cancel: %s %v", why, err)
	}
	if _, err := c.Prompt(ctx, id, "Write two steps, tea and cup, in your todo list with your todo tool. Then stop."); err != nil || len(u.plans()) == 0 {
		t.Errorf("plan: %v", err)
	}
	c.Stop()
	c = open(true)
	defer c.Stop()
	l, err := c.List(ctx, dir)
	if err != nil || len(l) != 1 || l[0].ID != id || l[0].Updated.IsZero() {
		t.Errorf("list %+v %v", l, err)
	}
	u.all = nil
	if _, err := c.Load(ctx, id, dir); err != nil || !strings.Contains(u.text(User), "touch made.txt") || !u.all[0].Past {
		t.Errorf("load %v %q", err, u.text(User))
	}
}

func (t *told) plans() (out []Update) {
	for _, u := range t.all {
		if u.Kind == Plan {
			out = append(out, u)
		}
	}
	return
}

func TestGrokForReal(t *testing.T) {
	bin := os.Getenv("LOCAL_GROK")
	if bin == "" {
		t.Skip("LOCAL_GROK")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	c, err := Start(ctx, Options{Command: Grok(bin), Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Stop()
	l, err := c.List(ctx, "")
	t.Logf("%+v, %d conversations, %v", c.Can, len(l), err)
	if !c.Can.List || !c.Can.Load || !c.Can.Close || err != nil {
		t.Error("it can less than it did")
	}
	if _, _, err := c.New(ctx, t.TempDir()); err != nil && !errors.Is(err, ErrSignIn) {
		t.Error(err)
	}
}
