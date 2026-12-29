package kubernetes

import (
	"context"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/internal/k8sapi"
	"github.com/dlebee/ask-shalom-poc/internal/k8scontroller"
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
	if a.Metadata.Namespace == "" {
		a.Metadata.Namespace = v1.AgentsNamespace
	}
	if err := agentNamespace(a.Metadata.Namespace); err != nil {
		return v1.Agent{}, err
	}
	obj := k8sapi.FromV1(a)
	obj.Status = v1.AgentStatus{} // the controller's to write
	err := t.client.Create(ctx, obj)
	// Only our own namespace is made: another one that is missing is more likely misspelled. It is made
	// only when it is missing, so whoever may not make namespaces can still use one that is there.
	if a.Metadata.Namespace == v1.AgentsNamespace && apierrors.IsNotFound(err) {
		ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: v1.AgentsNamespace}}
		if err := t.client.Create(ctx, ns); err != nil && !apierrors.IsAlreadyExists(err) {
			return v1.Agent{}, fmt.Errorf("making namespace %s: %w", v1.AgentsNamespace, err)
		}
		err = t.client.Create(ctx, obj)
	}
	if err != nil {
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

// DefaultSize: no CPU or memory limit, as pods have none unless asked.
func (t *Target) DefaultSize() v1.Size { return v1.Size{Disk: k8scontroller.DefaultDisk} }

// Resize changes the Agent; the controller gives its pod the new size, which starts it again.
func (t *Target) Resize(ctx context.Context, ref target.AgentRef, size v1.Size) error {
	if err := agentNamespace(ref.Namespace); err != nil {
		return err
	}
	a := &k8sapi.Agent{}
	if err := t.client.Get(ctx, types.NamespacedName{Namespace: ref.Namespace, Name: ref.Name}, a); err != nil {
		return err
	}
	old := a.Spec.Size().Or(t.DefaultSize())
	if err := a.Spec.SetSize(size); err != nil {
		return err
	}
	now := a.Spec.Size().Or(t.DefaultSize())
	if now == old {
		return nil
	}
	if err := t.fits(ctx, a); err != nil {
		return err
	}
	if was, want := v1.Bytes(old.Disk), v1.Bytes(now.Disk); want < was {
		return fmt.Errorf("a disk can't shrink: it has %s", old.Disk)
	} else if want > was {
		if err := t.canGrow(ctx, ref); err != nil {
			return err
		}
	}
	return t.client.Update(ctx, a)
}

// fits refuses a size no node could ever hold: the old pod would go and the new one never come.
func (t *Target) fits(ctx context.Context, a *k8sapi.Agent) error {
	want, err := k8scontroller.Resources(a.Spec.Resources)
	if err != nil {
		return err
	}
	nodes := &corev1.NodeList{}
	if err := t.client.List(ctx, nodes); err != nil {
		return err
	}
	for _, n := range nodes.Items {
		if want.Requests.Cpu().Cmp(*n.Status.Allocatable.Cpu()) <= 0 && want.Requests.Memory().Cmp(*n.Status.Allocatable.Memory()) <= 0 {
			return nil
		}
	}
	return fmt.Errorf("no node of %s is that big", t.ref.Name)
}

// canGrow says whether the workspace's storage class lets a claim ask for more.
func (t *Target) canGrow(ctx context.Context, ref target.AgentRef) error {
	pvc := &corev1.PersistentVolumeClaim{}
	if err := t.client.Get(ctx, types.NamespacedName{Namespace: ref.Namespace, Name: k8scontroller.WorkspaceClaim(ref.Name)}, pvc); err != nil {
		return client.IgnoreNotFound(err) // not made yet: it is made with the new size
	}
	sc := &storagev1.StorageClass{}
	if pvc.Spec.StorageClassName != nil && *pvc.Spec.StorageClassName != "" {
		if err := t.client.Get(ctx, types.NamespacedName{Name: *pvc.Spec.StorageClassName}, sc); err != nil {
			return err
		}
	}
	if sc.AllowVolumeExpansion == nil || !*sc.AllowVolumeExpansion {
		return fmt.Errorf("disks can't grow on %s: its storage class %q doesn't allow it", t.ref.Name, sc.Name)
	}
	return nil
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
