package kubernetes

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/internal/k8sapi"
	"github.com/dlebee/ask-shalom-poc/target"
)

func (t *Target) ListAgents(ctx context.Context, namespace string) ([]v1.Agent, error) {
	list := &k8sapi.AgentList{}
	if err := t.client.List(ctx, list, client.InNamespace(namespace)); err != nil {
		return nil, err
	}
	out := make([]v1.Agent, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, list.Items[i].V1())
	}
	return out, nil
}

func (t *Target) GetAgent(ctx context.Context, ref target.AgentRef) (v1.Agent, error) {
	a := &k8sapi.Agent{}
	if err := t.client.Get(ctx, types.NamespacedName{Namespace: ref.Namespace, Name: ref.Name}, a); err != nil {
		return v1.Agent{}, err
	}
	return a.V1(), nil
}

// CreateAgent creates the Agent only; the controller makes its workload.
func (t *Target) CreateAgent(ctx context.Context, a v1.Agent) (v1.Agent, error) {
	if err := agentNamespace(a.Metadata.Namespace); err != nil {
		return v1.Agent{}, err
	}
	obj := k8sapi.FromV1(a)
	obj.Status = v1.AgentStatus{} // the controller's to write
	if err := t.client.Create(ctx, obj); err != nil {
		return v1.Agent{}, err
	}
	return obj.V1(), nil
}

// DeleteAgent deletes the Agent; owner references take its StatefulSet, pod and workspace with it.
func (t *Target) DeleteAgent(ctx context.Context, ref target.AgentRef) error {
	if err := agentNamespace(ref.Namespace); err != nil {
		return err
	}
	a := &k8sapi.Agent{}
	a.Namespace, a.Name = ref.Namespace, ref.Name
	return client.IgnoreNotFound(t.client.Delete(ctx, a, client.PropagationPolicy("Background")))
}

func agentNamespace(ns string) error {
	switch ns {
	case "":
		return fmt.Errorf("an agent needs a namespace")
	case v1.SystemNamespace:
		return fmt.Errorf("namespace %s holds Ask Shalom itself, never agents", v1.SystemNamespace)
	}
	return nil
}
