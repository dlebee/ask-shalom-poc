package k8scontroller

import (
	"encoding/json"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/internal/k8sapi"
	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/session"
)

// Images says what runs in an agent's pod besides the program.
type Images struct {
	// Placeholder runs as the agent container when no program is registered for the agent's kind.
	Placeholder string
	// Sidecar is the Ask Shalom sidecar: the session service on localhost:7717 and the secrets.
	Sidecar        string
	SidecarCommand []string
}

const (
	agentContainer   = "agent"
	sidecarContainer = "ask-shalom"

	// The agent's home is its persistent disk: the program's login, its sessions and ~/work
	// (images/README.md). The agent images run as uid 1000.
	workspaceVolume = "workspace"
	workspacePath   = "/home/agent"
	DefaultDisk     = "10Gi"
	agentUID        = 1000

	// The tmux socket lives on a volume both containers mount: sessions run in the agent container
	// (its keeper owns the tmux server), the sidecar drives them through the socket (E006).
	tmuxVolume = "tmux"
	tmuxPath   = "/run/ask-shalom"
	tmuxSocket = tmuxPath + "/tmux.sock"

	// The login the owner made in the app, mounted for the keeper to place (session.LoginDir).
	loginVolume = "login"

	// Secrets are mounted on the sidecar only, never on the agent (experiment E022).
	secretsPath = "/run/secrets/askshalom"
)

// statefulSet is the workload of one Agent: 1 replica, its workspace PVC from a claim template, the
// agent container and the sidecar. It is the whole desired state; reconcile applies it.
func statefulSet(a *k8sapi.Agent, img Images) (*appsv1.StatefulSet, error) {
	size, err := resource.ParseQuantity(workspaceSize(a))
	if err != nil {
		return nil, fmt.Errorf("spec.workspace.size: %w", err)
	}
	agent, err := agentContainerFor(a, img)
	if err != nil {
		return nil, err
	}
	sidecar, err := sidecarContainerFor(a, img)
	if err != nil {
		return nil, err
	}
	inits, err := cloneContainers(a, agent)
	if err != nil {
		return nil, err
	}
	if agent.Resources, err = Resources(a.Spec.Resources); err != nil {
		return nil, err
	}
	labels := map[string]string{v1.LabelAgent: a.Name}

	return &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: a.Name, Namespace: a.Namespace, Labels: labels},
		Spec: appsv1.StatefulSetSpec{
			Replicas: ptr.To[int32](1),
			Selector: &metav1.LabelSelector{MatchLabels: labels},
			// The workspace goes with the Agent: deleting the Agent deletes the StatefulSet (owner
			// reference), and this deletes its PVC.
			PersistentVolumeClaimRetentionPolicy: &appsv1.StatefulSetPersistentVolumeClaimRetentionPolicy{
				WhenDeleted: appsv1.DeletePersistentVolumeClaimRetentionPolicyType,
				WhenScaled:  appsv1.RetainPersistentVolumeClaimRetentionPolicyType,
			},
			VolumeClaimTemplates: []corev1.PersistentVolumeClaim{{
				ObjectMeta: metav1.ObjectMeta{Name: workspaceVolume, Labels: labels},
				Spec: corev1.PersistentVolumeClaimSpec{
					AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
					Resources:   corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: size}},
				},
			}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{
					// Separate process namespaces keep the sidecar's secrets out of the agent's /proc.
					ShareProcessNamespace: ptr.To(false),
					// The agent gets no Kubernetes API token.
					AutomountServiceAccountToken: ptr.To(false),
					SecurityContext: &corev1.PodSecurityContext{
						RunAsUser: ptr.To[int64](agentUID), RunAsGroup: ptr.To[int64](agentUID), FSGroup: ptr.To[int64](agentUID),
					},
					NodeSelector:   nodeSelector(a.Spec.Placement),
					InitContainers: inits,
					Containers:     []corev1.Container{agent, sidecar},
					Volumes: append(secretVolumes(a),
						corev1.Volume{Name: tmuxVolume, VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
						// Optional, so signing in later needs no new pod.
						corev1.Volume{Name: loginVolume, VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: v1.LoginSecret(a.Name), Optional: ptr.To(true)}}}),
				},
			},
		},
	}, nil
}

// cloneContainers clones spec.workspace.repos into the workspace before the agent starts, with the
// agent's own image (it has git). Nothing for the placeholder image or when there are no repos.
func cloneContainers(a *k8sapi.Agent, agent corev1.Container) ([]corev1.Container, error) {
	if a.Spec.Workspace == nil || len(a.Spec.Workspace.Repos) == 0 {
		return nil, nil
	}
	script, err := v1.CloneScript(workspacePath+"/work", a.Spec.Workspace.Repos)
	if err != nil {
		return nil, fmt.Errorf("spec.workspace.repos: %w", err)
	}
	if len(agent.Args) == 0 {
		return nil, fmt.Errorf("spec.workspace.repos: program %q has no image with git", a.Spec.Program.Kind)
	}
	return []corev1.Container{{
		Name:            "clone",
		Image:           agent.Image,
		ImagePullPolicy: corev1.PullIfNotPresent,
		Command:         []string{"sh", "-c", script},
		Env:             []corev1.EnvVar{{Name: "HOME", Value: "/tmp"}},
		WorkingDir:      workspacePath,
		VolumeMounts:    []corev1.VolumeMount{{Name: workspaceVolume, MountPath: workspacePath}},
	}}, nil
}

// agentContainerFor runs the agent's program. Its image comes from the program registry; a kind
// no program is registered for gets the placeholder, so the pod still comes up.
func agentContainerFor(a *k8sapi.Agent, img Images) (corev1.Container, error) {
	c := corev1.Container{
		Name:            agentContainer,
		ImagePullPolicy: corev1.PullIfNotPresent,
		WorkingDir:      workspacePath,
		VolumeMounts: []corev1.VolumeMount{
			{Name: workspaceVolume, MountPath: workspacePath},
			{Name: tmuxVolume, MountPath: tmuxPath},
			{Name: loginVolume, MountPath: session.LoginDir, ReadOnly: true},
		},
	}
	if p, ok := program.Get(a.Spec.Program.Kind); ok {
		if err := p.Validate(a.Spec.Program); err != nil {
			return c, fmt.Errorf("spec.program: %w", err)
		}
		c.Image = p.Image(a.Spec.Program)
		// The agent images' entry point is the session binary; "keeper" keeps the tmux server.
		c.Args = []string{"keeper"}
		// It starts the sessions again after a restart, so it needs the program's options.
		own, err := json.Marshal(v1.AgentSpec{Program: a.Spec.Program})
		if err != nil {
			return c, err
		}
		c.Env = []corev1.EnvVar{{Name: "ASK_SHALOM_TMUX_SOCKET", Value: tmuxSocket}, {Name: "ASK_SHALOM_AGENT", Value: string(own)}, {Name: program.AgentNameEnv, Value: a.Name}}
		return c, nil
	}
	c.Image = img.Placeholder
	c.Command = []string{"sh", "-c", "trap 'exit 0' TERM; while :; do sleep 3600 & wait; done"}
	return c, nil
}

func sidecarContainerFor(a *k8sapi.Agent, img Images) (corev1.Container, error) {
	mounts := []corev1.VolumeMount{{Name: tmuxVolume, MountPath: tmuxPath}}
	for _, s := range a.Spec.Secrets {
		mounts = append(mounts, corev1.VolumeMount{Name: secretVolumeName(s), MountPath: secretsPath + "/" + s.Name, ReadOnly: true})
	}
	own := a.Spec
	own.Resources = nil // not the session service's business
	spec, err := json.Marshal(own)
	if err != nil {
		return corev1.Container{}, err
	}
	return corev1.Container{
		Name:            sidecarContainer,
		Image:           img.Sidecar,
		Command:         img.SidecarCommand,
		ImagePullPolicy: corev1.PullIfNotPresent,
		// Environment of ask-shalom-session (images/README.md).
		Env: []corev1.EnvVar{
			{Name: "ASK_SHALOM_MODE", Value: "sidecar"},
			{Name: "ASK_SHALOM_AGENT", Value: string(spec)},
			{Name: program.AgentNameEnv, Value: a.Name},
			{Name: "ASK_SHALOM_LISTEN", Value: fmt.Sprintf("127.0.0.1:%d", session.Port)},
			{Name: "ASK_SHALOM_STATUS_LISTEN", Value: fmt.Sprintf("0.0.0.0:%d", session.StatusPort)},
			{Name: "ASK_SHALOM_TMUX_SOCKET", Value: tmuxSocket},
			{Name: "ASK_SHALOM_WORKDIR", Value: workspacePath + "/work"},
		},
		// The status listener is the only port on the pod IP: login and session states, which the
		// controller copies to the Agent. It also tells the kubelet the service is up.
		Ports: []corev1.ContainerPort{{Name: "status", ContainerPort: session.StatusPort}},
		ReadinessProbe: &corev1.Probe{
			ProbeHandler:  corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: session.RouteStatus, Port: intstr.FromString("status")}},
			PeriodSeconds: 5,
		},
		VolumeMounts: mounts,
	}, nil
}

func secretVolumes(a *k8sapi.Agent) []corev1.Volume {
	var vols []corev1.Volume
	for _, s := range a.Spec.Secrets {
		src := &corev1.SecretVolumeSource{SecretName: s.Name}
		if s.Key != "" {
			src.Items = []corev1.KeyToPath{{Key: s.Key, Path: s.Key}}
		}
		vols = append(vols, corev1.Volume{Name: secretVolumeName(s), VolumeSource: corev1.VolumeSource{Secret: src}})
	}
	return vols
}

func secretVolumeName(s v1.SecretRef) string { return "secret-" + s.Name }

// nodeSelector places the pod. A host becomes a kubernetes.io/hostname selector rather than
// spec.nodeName: nodeName skips the scheduler, and with it the volume binding of the workspace.
func nodeSelector(p *v1.Placement) map[string]string {
	if p == nil || (p.Host == "" && len(p.Selector) == 0) {
		return nil
	}
	sel := map[string]string{}
	for k, v := range p.Selector {
		sel[k] = v
	}
	if p.Host != "" {
		sel[corev1.LabelHostname] = p.Host
	}
	return sel
}

// WorkspaceClaim is the PVC the StatefulSet makes for an agent's workspace.
func WorkspaceClaim(agent string) string { return workspaceVolume + "-" + agent + "-0" }

// Resources: an agent gets the size it asks for and no more, so the request is the limit.
func Resources(r *v1.Resources) (corev1.ResourceRequirements, error) {
	var out corev1.ResourceRequirements
	if r == nil {
		return out, nil
	}
	l := corev1.ResourceList{}
	for name, q := range map[corev1.ResourceName]string{corev1.ResourceCPU: r.CPU, corev1.ResourceMemory: r.Memory} {
		if q == "" {
			continue
		}
		v, err := resource.ParseQuantity(q)
		if err != nil {
			return out, fmt.Errorf("spec.resources.%s: %w", name, err)
		}
		l[name] = v
	}
	out.Requests, out.Limits = l, l.DeepCopy()
	return out, nil
}

func workspaceSize(a *k8sapi.Agent) string {
	if a.Spec.Workspace != nil && a.Spec.Workspace.Size != "" {
		return a.Spec.Workspace.Size
	}
	return DefaultDisk
}
