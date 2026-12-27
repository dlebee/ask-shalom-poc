package fake

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
)

// The app's turns go through shalom/router and shalom/tools, here over the demo world.
func TestTurnThroughRouter(t *testing.T) {
	be, err := backend.New(Wiring(true), filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		for _, c := range f.Contexts {
			if _, err := be.AddTarget(f, c); err != nil {
				t.Logf("add %s: %v", c, err)
			}
		}
	}
	agents := be.Agents()
	if len(agents) == 0 {
		t.Fatal("demo world has no agents")
	}
	a := agents[0]
	out, err := be.Send("ask " + a.Name + " to run the tests")
	if err != nil || len(out) != 2 {
		t.Fatalf("send: %v %+v", err, out)
	}
	reply := out[1]
	t.Logf("reply: %s route: %+v", reply.Text, reply.Route)
	if strings.Contains(reply.Text, "went wrong") || reply.Route == nil || reply.Route.Agent != a.Name {
		t.Fatalf("not routed: %+v", reply)
	}
}
