package backend

import "testing"

func TestNear(t *testing.T) {
	for _, x := range []struct {
		a, b string
		same bool
	}{{"credential", "credentail", true}, {"vault", "vaults", true}, {"vault", "fault", true}, {"main", "mail", false}, {"photos", "photo", true}, {"release31", "release32", false}, {"kubernetes", "cupboards", false}} {
		if near(x.a, x.b) != x.same {
			t.Errorf("%s, %s: not %v", x.a, x.b, x.same)
		}
	}
}
