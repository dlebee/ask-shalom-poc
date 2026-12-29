package backend

import "testing"

func TestKnown(t *testing.T) {
	f := &fleet{seen: []AgentView{{Target: "a", Namespace: "x", Name: "builder"}, {Target: "b", Namespace: "x", Name: "builder"}, {Target: "b", Namespace: "x", Name: "ops"}}}
	for id, want := range map[string]string{"ops": "b", "x/ops": "b", "a/x/builder": "a", "builder": "", "nobody": "", "": ""} {
		if a, ok := f.known(id); a.Target != want || ok != (want != "") {
			t.Errorf("%q: %+v %v", id, a, ok)
		}
	}
}
