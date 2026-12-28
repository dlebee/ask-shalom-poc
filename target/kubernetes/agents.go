package kubernetes

import (
	"context"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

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

// SetLogin keeps the login in the Secret "<agent>-login", owned by the Agent, so it goes with it.
func (t *Target) SetLogin(ctx context.Context, ref target.AgentRef, key string, login []byte) error {
	if err := agentNamespace(ref.Namespace); err != nil {
		return err
	}
	a := &k8sapi.Agent{}
	if err := t.client.Get(ctx, types.NamespacedName{Namespace: ref.Namespace, Name: ref.Name}, a); err != nil {
		return err
	}
	s := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: ref.Namespace, Name: v1.LoginSecret(ref.Name)}}
	if _, err := controllerutil.CreateOrUpdate(ctx, t.client, s, func() error {
		if s.UID != "" && s.Labels[v1.LabelAgent] != ref.Name {
			return fmt.Errorf("secret %s exists and isn't Ask Shalom's", s.Name)
		}
		s.Labels = map[string]string{v1.LabelAgent: ref.Name}
		s.Type = corev1.SecretTypeOpaque
		s.Data = map[string][]byte{key: login}
		return controllerutil.SetOwnerReference(a, s, t.client.Scheme())
	}); err != nil {
		return err
	}
	// A changed pod makes the kubelet look at its volumes now rather than within a minute or so. Only
	// a nudge: without it the login still arrives.
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: ref.Namespace, Name: ref.Name + "-0"}}
	patch := fmt.Sprintf(`{"metadata":{"annotations":{"askshalom.ai/login-at":%q}}}`, time.Now().UTC().Format(time.RFC3339Nano))
	_ = t.client.Patch(ctx, pod, client.RawPatch(types.MergePatchType, []byte(patch)))
	return nil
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
