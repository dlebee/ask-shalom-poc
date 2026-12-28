package kevasoctl

import (
	"testing"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	_ "github.com/dlebee/ask-shalom-poc/program/claude"
	"github.com/dlebee/ask-shalom-poc/session"
)

func TestSiloLoginAndUpdate(t *testing.T) {
	a := v1.Agent{Metadata: v1.ObjectMeta{Name: "x", Namespace: "n"}, Spec: v1.AgentSpec{Program: v1.ProgramSpec{Kind: "claude"}}}
	old := SiloFor(a, "u", map[string]string{"amd64": "1"})
	if s := old.Spec.Secrets; len(s) != 1 || s[0].Name != "x-login" || s[0].FilePath("token") != session.LoginDir+"/token" {
		t.Fatalf("login secret: %+v", s)
	}
	if updated(old, SiloFor(a, "u", map[string]string{"amd64": "1"})) != nil {
		t.Error("nothing changed, but it updates")
	}
	old.Status.Phase, old.Spec.Disk.Size = "Running", "50Gi"
	next := updated(old, SiloFor(a, "u", map[string]string{"amd64": "2"}))
	if next == nil || next.Spec.Daemons[0].Run == old.Spec.Daemons[0].Run || next.Spec.Disk.Size != "50Gi" {
		t.Errorf("a new build: %+v", next)
	}
}
