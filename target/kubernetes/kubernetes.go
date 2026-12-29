// Package kubernetes is the Kubernetes target: Agents are a CRD, the controller in the ask-shalom
// namespace turns each into a StatefulSet, and sessions are reached by port-forward to the agent
// pod's sidecar. Registered as platform "kubernetes".
package kubernetes

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apiextv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	deploy "github.com/dlebee/ask-shalom-poc/deploy/kubernetes"
	"github.com/dlebee/ask-shalom-poc/internal/k8sapi"
	"github.com/dlebee/ask-shalom-poc/internal/k8scrd"
	"github.com/dlebee/ask-shalom-poc/target"
)

func init() { target.Register("kubernetes", Open) }

const fieldOwner = client.FieldOwner("ask-shalom")

// The controller's Deployment, as deploy/kubernetes/controller.yaml installs it.
var controllerKey = types.NamespacedName{Namespace: v1.SystemNamespace, Name: "controller"}

type Target struct {
	ref    target.Ref
	config *rest.Config
	client client.Client
}

// Open connects to the cluster named by ref: its kubeconfig (empty: the usual KUBECONFIG and
// ~/.kube/config) and context (empty: the current one).
func Open(_ context.Context, ref target.Ref) (target.Target, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = target.Path(ref.Config)
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{CurrentContext: ref.Context}).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("kubeconfig: %w", err)
	}

	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{corev1.AddToScheme, appsv1.AddToScheme, storagev1.AddToScheme, apiextv1.AddToScheme, k8sapi.AddToScheme} {
		if err := add(scheme); err != nil {
			return nil, err
		}
	}
	c, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		return nil, err
	}
	return &Target{ref: ref, config: cfg, client: c}, nil
}

func (t *Target) Ref() target.Ref { return t.ref }

func (t *Target) Health(ctx context.Context) (target.Health, error) {
	var h target.Health
	dc, err := discovery.NewDiscoveryClientForConfig(t.config)
	if err != nil {
		return h, err
	}
	v, err := dc.ServerVersion()
	if err != nil {
		h.Message = err.Error()
		return h, nil
	}
	h.Reachable, h.Version = true, v.GitVersion

	crd := &apiextv1.CustomResourceDefinition{}
	switch err := t.client.Get(ctx, types.NamespacedName{Name: k8scrd.Name}, crd); {
	case err == nil:
		h.DefinitionInstalled = established(crd)
	case !apierrors.IsNotFound(err):
		return h, err
	}

	h.ControllerState, h.Message, err = t.controllerState(ctx)
	return h, err
}

func established(crd *apiextv1.CustomResourceDefinition) bool {
	for _, c := range crd.Status.Conditions {
		if c.Type == apiextv1.Established {
			return c.Status == apiextv1.ConditionTrue
		}
	}
	return false
}

func (t *Target) controllerState(ctx context.Context) (state, message string, err error) {
	d := &appsv1.Deployment{}
	if err := t.client.Get(ctx, controllerKey, d); err != nil {
		if apierrors.IsNotFound(err) {
			return "missing", "", nil
		}
		return "", "", err
	}
	if d.Status.AvailableReplicas < 1 {
		return "degraded", "controller has no available replica", nil
	}
	return "healthy", "", nil
}

// InstallDefinition server-side applies the CRD and the controller; applying again changes nothing.
// The controller image must be reachable by the cluster (on kind: deploy/kubernetes/kind.sh).
func (t *Target) InstallDefinition(ctx context.Context) error {
	crd, err := runtime.DefaultUnstructuredConverter.ToUnstructured(k8scrd.CRD())
	if err != nil {
		return err
	}
	delete(crd, "status") // the API server owns it
	objs, err := decodeAll(deploy.Controller)
	if err != nil {
		return err
	}
	// The CRD first: the controller watches Agents from its first second.
	for _, o := range append([]*unstructured.Unstructured{{Object: crd}}, objs...) {
		if err := t.client.Apply(ctx, client.ApplyConfigurationFromUnstructured(o), fieldOwner, client.ForceOwnership); err != nil {
			return fmt.Errorf("%s %s: %w", o.GetKind(), o.GetName(), err)
		}
	}
	return nil
}

func decodeAll(manifest []byte) ([]*unstructured.Unstructured, error) {
	dec := utilyaml.NewYAMLOrJSONDecoder(bytes.NewReader(manifest), 4096)
	var out []*unstructured.Unstructured
	for {
		u := &unstructured.Unstructured{}
		if err := dec.Decode(&u.Object); err != nil {
			if errors.Is(err, io.EOF) {
				return out, nil
			}
			return nil, err
		}
		if len(u.Object) > 0 {
			out = append(out, u)
		}
	}
}

func (t *Target) Hosts(ctx context.Context) ([]target.Host, error) {
	nodes := &corev1.NodeList{}
	if err := t.client.List(ctx, nodes); err != nil {
		return nil, err
	}
	hosts := make([]target.Host, 0, len(nodes.Items))
	for _, n := range nodes.Items {
		hosts = append(hosts, target.Host{Name: n.Name, Labels: n.Labels,
			CPUs: int(n.Status.Allocatable.Cpu().Value()), MemoryGiB: int(n.Status.Allocatable.Memory().Value() >> 30)})
	}
	return hosts, nil
}
