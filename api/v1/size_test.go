package v1

import "testing"

func TestSizeClean(t *testing.T) {
	for _, c := range []struct{ in, want Size }{
		{Size{"4 cores", "8 GB", "50"}, Size{"4", "8Gi", "50Gi"}},
		{Size{"500m", "512Mi", "1tb"}, Size{"500m", "512Mi", "1Ti"}},
		{Size{"2 vCPU", "8gib", ""}, Size{"2", "8Gi", ""}},
		{Size{}, Size{}},
	} {
		if got, err := c.in.Clean(); err != nil || got != c.want {
			t.Errorf("%+v: %+v %v", c.in, got, err)
		}
	}
	for _, bad := range []Size{{CPU: "0"}, {CPU: "lots"}, {Memory: "0Gi"}, {Memory: "-1Gi"}, {Disk: "8 bananas"}, {Memory: "8Gi; x"}} {
		if got, err := bad.Clean(); err == nil {
			t.Errorf("%+v became %+v", bad, got)
		}
	}
}

func TestSetSize(t *testing.T) {
	s := AgentSpec{Workspace: &Workspace{Repos: []Repo{{URL: "u"}}}}
	if err := s.SetSize(Size{CPU: "4", Disk: "30"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSize(Size{Memory: "8GB"}); err != nil {
		t.Fatal(err)
	}
	if s.Size() != (Size{"4", "8Gi", "30Gi"}) || len(s.Workspace.Repos) != 1 {
		t.Errorf("%+v", s)
	}
	if Bytes("8Gi") != 8<<30 || Bytes("x") != 0 || Bytes("99999999999Ti") != 0 {
		t.Error("Bytes")
	}
}
