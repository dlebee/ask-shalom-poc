package kevasoctl

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	_ "github.com/dlebee/ask-shalom-poc/program/claude"
	"github.com/dlebee/ask-shalom-poc/session"
)

func TestSiloLoginAndUpdate(t *testing.T) {
	a := v1.Agent{Metadata: v1.ObjectMeta{Name: "x", Namespace: "n"}, Spec: v1.AgentSpec{Program: v1.ProgramSpec{Kind: "claude"}}}
	old := SiloFor(a, "u", map[string]string{"amd64": "1"}, true)
	if s := old.Spec.Secrets; len(s) != 1 || s[0].Name != "x-login" || s[0].FilePath("token") != session.LoginDir+"/token" {
		t.Fatalf("login secret: %+v", s)
	}
	if updated(old, SiloFor(a, "u", map[string]string{"amd64": "1"}, true)) != nil {
		t.Error("nothing changed, but it updates")
	}
	old.Status.Phase, old.Spec.Disk.Size = "Running", "50Gi"
	next := updated(old, SiloFor(a, "u", map[string]string{"amd64": "2"}, true))
	if next == nil || next.Spec.Daemons[0].Run == old.Spec.Daemons[0].Run || next.Spec.Disk.Size != "50Gi" {
		t.Errorf("a new build: %+v", next)
	}
}

func TestResize(t *testing.T) {
	sha := map[string]string{"amd64": "1"}
	a := v1.Agent{Metadata: v1.ObjectMeta{Name: "x", Namespace: "n"}, Spec: v1.AgentSpec{Program: v1.ProgramSpec{Kind: "claude"}}}
	old, legacy := SiloFor(a, "u", sha, true), SiloFor(a, "u", sha, false)
	now := time.Now()
	if resized(old, SiloFor(a, "u", sha, true), now) != nil {
		t.Error("the same size, but it is made again")
	}
	if err := a.Spec.SetSize(v1.Size{CPU: "4", Disk: "50Gi"}); err != nil {
		t.Fatal(err)
	}
	next := resized(old, SiloFor(a, "u", sha, true), now)
	if next == nil || next.Spec.Reset == "" || next.Spec.Resources.Requests.CPU != "4" || next.Spec.Resources.Requests.Memory != "4Gi" || !HasHome(next) {
		t.Fatalf("resized: %+v", next)
	}
	if resized(next, SiloFor(a, "u", sha, true), now) != nil {
		t.Error("made again twice")
	}
	// Its home is on the disk a reset wipes: never.
	if resized(legacy, SiloFor(a, "u", sha, false), now) != nil {
		t.Error("an agent without a home volume would lose its files")
	}
	if c := ClaimFor(a, "u"); c.Spec.Size != "50Gi" || c.Name != old.Spec.Volumes[0].Claim {
		t.Errorf("claim: %+v", c)
	}
}

// Files are read from the home the agent's own process has, on both kinds of silo.
func TestHome(t *testing.T) {
	for _, onVolume := range []bool{true, false} {
		s := SiloFor(v1.Agent{Metadata: v1.ObjectMeta{Name: "a", Namespace: "n"}, Spec: v1.AgentSpec{Program: v1.ProgramSpec{Kind: "claude"}}}, "u", map[string]string{"amd64": "1"}, onVolume)
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if other := map[bool]string{true: oldHome, false: homePath}[onVolume]; Home(s) == other || !strings.Contains(string(b), Home(s)) {
			t.Errorf("volume %v: %s", onVolume, Home(s))
		}
	}
}
