// Package k8scontroller turns each Agent into its workload and reports the workload's state back on
// the Agent's status. It is the whole Kubernetes controller; cmd/controller-k8s only wires it up.
package k8scontroller

import (
	"context"
	"fmt"
	"net"
	"reflect"
	"strconv"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/internal/k8sapi"
	"github.com/dlebee/ask-shalom-poc/internal/sessionstatus"
	"github.com/dlebee/ask-shalom-poc/session"
)

type Reconciler struct {
	client.Client
	Images Images
}

// SetupWithManager reconciles an Agent when it changes, when its StatefulSet changes, and when its
// pod changes (the pod carries the agent label, so it maps straight back to its Agent).
func (r *Reconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&k8sapi.Agent{}).
		Owns(&appsv1.StatefulSet{}).
		Watches(&corev1.Pod{}, handler.EnqueueRequestsFromMapFunc(agentOfPod)).
		Complete(r)
}

func agentOfPod(_ context.Context, o client.Object) []reconcile.Request {
	name, ok := o.GetLabels()[v1.LabelAgent]
	if !ok {
		return nil
	}
	return []reconcile.Request{{NamespacedName: types.NamespacedName{Namespace: o.GetNamespace(), Name: name}}}
}

// StatusEvery is how often a Ready agent's login and sessions are read again.
var StatusEvery = 10 * time.Second

func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	err := r.reconcile(ctx, req)
	if apierrors.IsConflict(err) {
		// Read an older copy than the server has; the newer one is already on its way.
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}
	return ctrl.Result{RequeueAfter: StatusEvery}, err
}

func (r *Reconciler) reconcile(ctx context.Context, req ctrl.Request) error {
	agent := &k8sapi.Agent{}
	if err := r.Get(ctx, req.NamespacedName, agent); err != nil {
		// Gone: the garbage collector removes what it owned.
		return client.IgnoreNotFound(err)
	}
	if agent.DeletionTimestamp != nil {
		return nil
	}

	if agent.Namespace == v1.SystemNamespace {
		return r.setStatus(ctx, agent, v1.AgentStatus{Phase: v1.PhaseFailed, Message: "agents may not run in the " + v1.SystemNamespace + " namespace"})
	}

	sts, err := r.applyWorkload(ctx, agent)
	if apierrors.IsConflict(err) {
		return err
	}
	if err != nil {
		log.FromContext(ctx).Error(err, "applying workload")
		return r.setStatus(ctx, agent, v1.AgentStatus{Phase: v1.PhaseFailed, Message: err.Error()})
	}

	if err := r.growDisk(ctx, agent); err != nil {
		log.FromContext(ctx).Error(err, "growing the workspace")
	}

	phase, message, host, podIP, err := r.observe(ctx, sts)
	if err != nil {
		return err
	}
	want := agent.Status
	want.Phase, want.Message, want.Host = phase, message, host
	if phase == v1.PhaseReady {
		r.readSessionStatus(ctx, podIP, &want)
	}
	return r.setStatus(ctx, agent, want)
}

// applyWorkload creates the Agent's StatefulSet, or brings an existing one's pod template in line.
// Claim templates and the selector are immutable once created, so only the template is updated.
func (r *Reconciler) applyWorkload(ctx context.Context, agent *k8sapi.Agent) (*appsv1.StatefulSet, error) {
	want, err := statefulSet(agent, r.Images)
	if err != nil {
		return nil, err
	}
	sts := &appsv1.StatefulSet{ObjectMeta: want.ObjectMeta}
	_, err = controllerutil.CreateOrUpdate(ctx, r.Client, sts, func() error {
		if sts.CreationTimestamp.IsZero() {
			sts.Spec = want.Spec
		} else {
			sts.Spec.Template = want.Spec.Template
		}
		sts.Labels = want.Labels
		return controllerutil.SetControllerReference(agent, sts, r.Scheme())
	})
	return sts, err
}

// growDisk asks for a bigger workspace when the Agent does; its storage class decides if it can grow.
func (r *Reconciler) growDisk(ctx context.Context, agent *k8sapi.Agent) error {
	want, err := resource.ParseQuantity(workspaceSize(agent))
	if err != nil {
		return err
	}
	pvc := &corev1.PersistentVolumeClaim{}
	if err := r.Get(ctx, types.NamespacedName{Namespace: agent.Namespace, Name: WorkspaceClaim(agent.Name)}, pvc); err != nil {
		return client.IgnoreNotFound(err)
	}
	if pvc.Labels[v1.LabelAgent] != agent.Name || want.Cmp(pvc.Spec.Resources.Requests[corev1.ResourceStorage]) <= 0 {
		return nil
	}
	old := pvc.DeepCopy()
	pvc.Spec.Resources.Requests[corev1.ResourceStorage] = want
	return r.Patch(ctx, pvc, client.MergeFrom(old))
}

// observe reads the agent's pod and says where it stands.
func (r *Reconciler) observe(ctx context.Context, sts *appsv1.StatefulSet) (v1.Phase, string, string, string, error) {
	pod := &corev1.Pod{}
	err := r.Get(ctx, types.NamespacedName{Namespace: sts.Namespace, Name: sts.Name + "-0"}, pod)
	if apierrors.IsNotFound(err) {
		return v1.PhasePending, "waiting for the pod", "", "", nil
	}
	if err != nil {
		return "", "", "", "", err
	}

	for _, cs := range pod.Status.ContainerStatuses {
		if w := cs.State.Waiting; w != nil && failing[w.Reason] {
			return v1.PhaseFailed, fmt.Sprintf("%s: %s %s", cs.Name, w.Reason, w.Message), pod.Spec.NodeName, "", nil
		}
	}
	if podReady(pod) {
		return v1.PhaseReady, "", pod.Spec.NodeName, pod.Status.PodIP, nil
	}
	for _, c := range pod.Status.Conditions {
		if c.Type == corev1.PodScheduled && c.Status == corev1.ConditionFalse && c.Reason == corev1.PodReasonUnschedulable {
			if want := sts.Status.UpdateRevision; want != "" && pod.Labels[appsv1.ControllerRevisionHashLabelKey] != want {
				// The size has changed since, but a StatefulSet waits for this pod to run before it
				// replaces it, which it never will. Nothing runs in it.
				err := r.Delete(ctx, pod, client.Preconditions{UID: &pod.UID, ResourceVersion: &pod.ResourceVersion})
				return v1.PhasePending, "waiting for the pod", "", "", client.IgnoreNotFound(err)
			}
			return v1.PhasePending, "no node has room for it: " + c.Message, "", "", nil
		}
	}
	return v1.PhasePending, "pod " + string(pod.Status.Phase), pod.Spec.NodeName, "", nil
}

// readSessionStatus copies the sidecar's status listener (login, session states) into st. A failed
// read leaves the last values: status is a hint, the session service is the truth.
func (r *Reconciler) readSessionStatus(ctx context.Context, podIP string, st *v1.AgentStatus) {
	if podIP == "" {
		return
	}
	got, err := sessionstatus.Get(ctx, net.JoinHostPort(podIP, strconv.Itoa(session.StatusPort)))
	if err != nil {
		log.FromContext(ctx).V(1).Info("session status", "err", err.Error())
		return
	}
	sessionstatus.Apply(got, st)
}

// Container waits that won't clear without a change to the Agent or the cluster.
var failing = map[string]bool{
	"ErrImagePull":               true,
	"ImagePullBackOff":           true,
	"InvalidImageName":           true,
	"CrashLoopBackOff":           true,
	"CreateContainerConfigError": true,
}

func podReady(pod *corev1.Pod) bool {
	for _, c := range pod.Status.Conditions {
		if c.Type == corev1.PodReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

// setStatus writes the status through the /status subresource, and only when something changed.
func (r *Reconciler) setStatus(ctx context.Context, agent *k8sapi.Agent, want v1.AgentStatus) error {
	want.Workload = &v1.WorkloadRef{Kind: "StatefulSet", Name: agent.Name}
	want.Updated = agent.Status.Updated
	if reflect.DeepEqual(want, agent.Status) {
		return nil
	}
	now := time.Now().UTC().Truncate(time.Second)
	want.Updated = &now
	agent.Status = want
	return r.Status().Update(ctx, agent)
}
