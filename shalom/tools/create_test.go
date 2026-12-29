package tools

import (
	"context"
	"strings"
	"testing"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/target"
)

type maker struct {
	target.Target
	made []v1.Agent
}

func (m *maker) DefaultSize() v1.Size { return v1.Size{CPU: "2", Memory: "4Gi", Disk: "20Gi"} }
func (m *maker) Hosts(context.Context) ([]target.Host, error) {
	return []target.Host{{Name: "home-w1", CPUs: 7, MemoryGiB: 30}, {Name: "home-w2", CPUs: 7, MemoryGiB: 30}}, nil
}
func (m *maker) ListAgents(context.Context, string) ([]v1.Agent, error) {
	return []v1.Agent{{Metadata: v1.ObjectMeta{Name: "coder"}, Status: v1.AgentStatus{Host: "home-w2"}}}, nil
}
func (m *maker) CreateAgent(_ context.Context, a v1.Agent) (v1.Agent, error) {
	m.made = append(m.made, a)
	return a, nil
}

func TestCreateAsksFirst(t *testing.T) {
	m := &maker{}
	s := New([]target.Ref{{Name: "home"}})
	s.Open = func(context.Context, target.Ref) (target.Target, error) { return m, nil }
	do := func(more map[string]any) (string, error) {
		a := map[string]any{"name": "ada", "program": "claude"}
		for k, v := range more {
			a[k] = v
		}
		return s.createAgent(t.Context(), a)
	}
	if _, err := do(nil); err == nil || len(m.made) > 0 || !strings.Contains(err.Error(), "2 CPU, 4Gi memory, 20Gi disk") || !strings.Contains(err.Error(), "home-w2") {
		t.Fatal(err, m.made)
	}
	if _, err := do(map[string]any{"useDefaults": true, "host": "w3"}); err == nil || len(m.made) > 0 {
		t.Fatal(err, m.made)
	}
	if out, err := do(map[string]any{"useDefaults": true}); err != nil || len(m.made) != 1 || m.made[0].Spec.Placement != nil || !strings.Contains(out, "with 2 CPU, 4Gi memory, 20Gi disk") {
		t.Fatal(out, err)
	}
	if out, err := do(map[string]any{"disk": "50Gi", "host": "W2"}); err != nil || m.made[1].Spec.Placement.Host != "home-w2" || m.made[1].Spec.Size().Disk != "50Gi" || !strings.Contains(out, "2 CPU, 4Gi memory, 50Gi disk") {
		t.Fatal(out, err)
	}
	if out, err := s.listHosts(t.Context(), map[string]any{"target": "Home"}); err != nil || !strings.Contains(out, `"name":"home-w2","cpus":7,"memoryGiB":30,"agents":["coder"]`) {
		t.Fatal(out, err)
	}
}
