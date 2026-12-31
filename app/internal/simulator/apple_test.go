package simulator

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/simulator/hand"
)

// TestMain: the test is its own helper, as the app is.
func TestMain(m *testing.M) {
	if len(os.Args) == 4 && os.Args[1] == hand.Command {
		os.Exit(hand.Run(os.Args[2], os.Args[3]))
	}
	os.Exit(m.Run())
}

// TestAppleForReal starts one of Apple's simulators and uses it: ASKSHALOM_IPHONE=its UDID. ASKSHALOM_PICTURES=a folder keeps
// what was on its screen.
func TestAppleForReal(t *testing.T) {
	u := os.Getenv("ASKSHALOM_IPHONE")
	if u == "" {
		t.Skip("ASKSHALOM_IPHONE isn't set")
	}
	a, id, ctx := New(Found), "ios:"+u, context.Background()
	defer a.Close()
	if find(a.List(ctx), id).State == "off" {
		if err := a.Boot(ctx, id); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := a.Off(ctx, id); err != nil {
				t.Error(err)
			}
		}()
		began := time.Now()
		if _, err := runFor(ctx, 5*time.Minute, "xcrun", "simctl", "bootstatus", u); err != nil {
			t.Fatal(err)
		}
		t.Log("on after", time.Since(began))
		time.Sleep(5 * time.Second)
	}
	n := 0
	look := func(name, have string) Picture {
		t.Helper()
		p, err := a.Look(ctx, id, have)
		if err != nil || !p.Touch {
			t.Fatal(name, err, "touch:", p.Touch)
		}
		if to := os.Getenv("ASKSHALOM_PICTURES"); to != "" && !p.Same {
			n++
			_, b, _ := strings.Cut(p.Data, ",")
			j, _ := base64.StdEncoding.DecodeString(b)
			_ = os.WriteFile(filepath.Join(to, string(rune('a'+n))+"-"+name+".jpg"), j, 0o600)
		}
		return p
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	drag := func(x, y, toX, toY float64) {
		must(a.Finger(ctx, id, "down", x, y))
		for i := range 12 {
			f := float64(i+1) / 12
			must(a.Finger(ctx, id, "move", x+(toX-x)*f, y+(toY-y)*f))
			time.Sleep(15 * time.Millisecond)
		}
		must(a.Finger(ctx, id, "up", toX, toY))
	}
	began := time.Now()
	p := look("home", "")
	t.Log("first picture after", time.Since(began), len(p.Data)/1024, "KB")
	began = time.Now()
	for range 20 {
		if _, err := a.Look(ctx, id, ""); err != nil {
			t.Fatal(err)
		}
	}
	t.Log("a picture takes", time.Since(began)/20)
	drag(.8, .5, .2, .5) // the next page
	time.Sleep(1500 * time.Millisecond)
	if look("next-page", p.Version).Same {
		t.Error("a swipe changed nothing")
	}
	must(a.Press(ctx, id, "home"))
	time.Sleep(1500 * time.Millisecond)
	look("home-again", "")
	must(a.Link(ctx, id, "x-apple-reminderkit://"))
	time.Sleep(5 * time.Second)
	look("reminders", "")
	must(a.Press(ctx, id, "home"))
	time.Sleep(2 * time.Second)
	look("home-from-app", "")
	drag(.5, .4, .5, .7) // Search
	time.Sleep(2 * time.Second)
	must(a.Type(ctx, id, "Sett"))
	time.Sleep(time.Second)
	must(a.Type(ctx, id, "é"))
	time.Sleep(time.Second)
	look("typed", "")
	must(a.Press(ctx, id, "delete"))
	time.Sleep(2 * time.Second)
	must(a.Press(ctx, id, "enter"))
	time.Sleep(4 * time.Second)
	look("settings", "")
	began, n0 := time.Now(), 0
	go drag(.5, .8, .5, .3)
	for v := ""; time.Since(began) < time.Second; n0++ {
		p, err := a.Look(ctx, id, v)
		must(err)
		v = p.Version
	}
	t.Log(n0, "pictures in the second of a scroll")
	look("scrolled", "")
	must(a.Press(ctx, id, "lock"))
	time.Sleep(2 * time.Second)
	look("locked", "")
}
