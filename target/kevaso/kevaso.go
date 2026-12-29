// Package kevaso is the Kevaso target: Agents are a defined kind (askshalom.ai/v1 Agent), each
// runs in a silo kept by controller-kevaso in namespace ask-shalom, and sessions are reached
// through an exec relay into the agent's silo.
package kevaso

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"

	"kevaso.com/core/api/client"
	"kevaso.com/core/api/meta"
	kv1 "kevaso.com/core/api/v1"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/internal/kevasoctl"
	"github.com/dlebee/ask-shalom-poc/internal/kevasodef"
	"github.com/dlebee/ask-shalom-poc/internal/kevasoexec"
	"github.com/dlebee/ask-shalom-poc/target"
)

// Platform is the name this target registers under.
const Platform = "kevaso"

// BinDirEnv names the folder with the linux builds of controller-kevaso that InstallDefinition
// uploads (controller-kevaso-linux-amd64, -arm64; deploy/kevaso/build.sh makes them). Default:
// deploy/kevaso/bin under the working folder.
const BinDirEnv = "ASK_SHALOM_KEVASO_BIN"

func init() {
	target.Register(Platform, func(ctx context.Context, ref target.Ref) (target.Target, error) {
		return Open(ref)
	})
}

type Target struct {
	ref target.Ref
	c   *client.Client
}

// Open builds the target from its ref (kvo config file and context).
func Open(ref target.Ref) (*Target, error) {
	c, err := ClientFromConfig(target.Path(ref.Config), ref.Context)
	if err != nil {
		return nil, err
	}
	return &Target{ref: ref, c: c}, nil
}

// Client is the Kevaso API client (for tools and tests).
func (t *Target) Client() *client.Client { return t.c }

func (t *Target) Ref() target.Ref { return t.ref }

func (t *Target) Health(ctx context.Context) (target.Health, error) {
	var h target.Health
	l, err := t.c.List(ctx, "Host", "")
	if err != nil {
		h.Message = err.Error()
		return h, nil
	}
	h.Reachable = true
	for _, raw := range l.Items {
		var host kv1.Host
		if json.Unmarshal(raw, &host) == nil && host.Spec.Components.ControlPlane != nil && host.Status.Version != "" {
			h.Version = host.Status.Version
			break
		}
	}
	var kd kv1.KindDefinition
	switch err := t.c.Get(ctx, "KindDefinition", "", kevasodef.Name, &kd); {
	case err == nil:
		h.DefinitionInstalled = true
	case !client.IsNotFound(err):
		h.Message = "kind definition: " + err.Error()
	}
	var silo kv1.Silo
	switch err := t.c.Get(ctx, "Silo", v1.SystemNamespace, kevasodef.ControllerSilo, &silo); {
	case client.IsNotFound(err):
		h.ControllerState = "missing"
	case err != nil:
		h.ControllerState = "degraded"
		h.Message = "controller: " + err.Error()
	default:
		h.ControllerState = "degraded"
		d := daemonState(&silo, kevasodef.ControllerDaemon)
		if silo.Status.Phase == "Running" && d == "Running" {
			h.ControllerState = "healthy"
		} else if h.Message == "" {
			h.Message = fmt.Sprintf("controller silo %s, daemon %s", dash(silo.Status.Phase), dash(d))
		}
	}
	return h, nil
}

func (t *Target) Hosts(ctx context.Context) ([]target.Host, error) {
	l, err := t.c.List(ctx, "Host", "")
	if err != nil {
		return nil, err
	}
	var out []target.Host
	for _, raw := range l.Items {
		var host kv1.Host
		if err := json.Unmarshal(raw, &host); err != nil {
			return nil, err
		}
		if host.Spec.Components.Worker == nil || host.Spec.Unschedulable {
			continue
		}
		labels := map[string]string{"kevaso.com/hostname": host.Name}
		for k, v := range host.Labels {
			labels[k] = v
		}
		if host.Status.Arch != "" {
			labels["kevaso.com/arch"] = host.Status.Arch
		}
		out = append(out, target.Host{Name: host.Name, Labels: labels,
			CPUs: int(host.Status.Allocatable.CPU), MemoryGiB: int(v1.Bytes(string(host.Status.Allocatable.Memory)) >> 30)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (t *Target) ListAgents(ctx context.Context, namespace string) ([]v1.Agent, error) {
	l, err := t.c.List(ctx, kevasodef.Resource, namespace)
	if err != nil {
		if client.IsNotFound(err) {
			return nil, ErrNoDefinition
		}
		return nil, err
	}
	out := make([]v1.Agent, 0, len(l.Items))
	for _, raw := range l.Items {
		var a v1.Agent
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

// ErrNoDefinition: the Agent kind isn't installed on this target (InstallDefinition).
var ErrNoDefinition = errors.New("the Agent kind is not installed on this Kevaso cluster")

func (t *Target) GetAgent(ctx context.Context, ref target.AgentRef) (v1.Agent, error) {
	var u kv1.Unstructured
	if err := t.c.Get(ctx, kevasodef.Resource, ref.Namespace, ref.Name, &u); err != nil {
		return v1.Agent{}, err
	}
	return kevasodef.ToAgent(&u)
}

func (t *Target) CreateAgent(ctx context.Context, a v1.Agent) (v1.Agent, error) {
	if a.Metadata.Namespace == "" {
		a.Metadata.Namespace = v1.AgentsNamespace
	}
	if a.Metadata.Namespace == v1.SystemNamespace {
		return a, fmt.Errorf("namespace %s is Ask Shalom's own: agents go in any other", v1.SystemNamespace)
	}
	if a.Spec.Program.Kind == "" {
		return a, errors.New("spec.program.kind is required")
	}
	u, err := kevasodef.FromAgent(a)
	if err != nil {
		return a, err
	}
	err = t.c.Create(ctx, u)
	if a.Metadata.Namespace == v1.AgentsNamespace && client.IsNotFound(err) { // only ours: another one is more likely misspelled
		ns := &kv1.Namespace{TypeMeta: meta.TypeMeta{APIVersion: "kevaso/v1", Kind: "Namespace"}, ObjectMeta: meta.ObjectMeta{Name: v1.AgentsNamespace}}
		if err := t.c.Create(ctx, ns); err != nil && !client.IsAlreadyExists(err) {
			return a, fmt.Errorf("making namespace %s: %w", v1.AgentsNamespace, err)
		}
		err = t.c.Create(ctx, u)
	}
	if err != nil {
		return a, err
	}
	return kevasodef.ToAgent(u)
}

// SetLogin keeps the login in the Secret "<agent>-login", which nobody can read back. The agent's silo
// names it (kevasoctl.SiloFor), so the host writes it into the silo's memory, now and when it changes.
func (t *Target) SetLogin(ctx context.Context, ref target.AgentRef, key string, login []byte) error {
	if ref.Namespace == "" || ref.Namespace == v1.SystemNamespace {
		return fmt.Errorf("no agents in namespace %q", ref.Namespace)
	}
	if _, err := t.GetAgent(ctx, ref); err != nil {
		return err
	}
	name, readable := v1.LoginSecret(ref.Name), false
	s := &kv1.Secret{
		TypeMeta:   meta.TypeMeta{APIVersion: "kevaso/v1", Kind: "Secret"},
		ObjectMeta: meta.ObjectMeta{Namespace: ref.Namespace, Name: name, Labels: map[string]string{v1.LabelAgent: ref.Name}},
		Spec: kv1.SecretSpec{ValueReadable: &readable, AllowedDelivery: []string{kv1.DeliverFile},
			Data: map[string][]byte{key: login}},
	}
	err := t.c.Create(ctx, s)
	if err == nil || !client.IsAlreadyExists(err) {
		return err
	}
	var cur kv1.Secret
	if err := t.c.Get(ctx, "Secret", ref.Namespace, name, &cur); err != nil {
		return err
	}
	if cur.Labels[v1.LabelAgent] != ref.Name {
		return fmt.Errorf("secret %s exists and isn't Ask Shalom's", name)
	}
	cur.Spec.Data = map[string][]byte{key: login}
	return t.c.Update(ctx, &cur)
}

// deleteLogin removes the agent's login, if it is Ask Shalom's.
func (t *Target) deleteLogin(ctx context.Context, ref target.AgentRef) error {
	var s kv1.Secret
	if err := t.c.Get(ctx, "Secret", ref.Namespace, v1.LoginSecret(ref.Name), &s); err != nil {
		return client.IgnoreNotFound(err)
	}
	if s.Labels[v1.LabelAgent] != ref.Name {
		return nil
	}
	return client.IgnoreNotFound(t.c.Delete(ctx, "Secret", s.Namespace, s.Name, client.SameObject(&s)))
}

// DeleteAgent deletes the Agent, its login and its silo (Kevaso doesn't cascade; the controller would too,
// but the client doesn't wait for it).
func (t *Target) DeleteAgent(ctx context.Context, ref target.AgentRef) error {
	// Its home, read first: once the claim is gone nothing says which volume was its.
	var home kv1.VolumeClaim
	if err := t.c.Get(ctx, "VolumeClaim", ref.Namespace, kevasoctl.HomeClaim(ref.Name), &home); err != nil && !client.IsNotFound(err) {
		return err
	}
	if err := t.c.Delete(ctx, kevasodef.Resource, ref.Namespace, ref.Name); err != nil && !client.IsNotFound(err) {
		return err
	}
	if err := t.deleteLogin(ctx, ref); err != nil {
		return err
	}
	l, err := t.c.List(ctx, "Silo", ref.Namespace)
	if err != nil {
		return err
	}
	for _, raw := range l.Items {
		var s kv1.Silo
		if err := json.Unmarshal(raw, &s); err != nil {
			return err
		}
		if s.Labels[v1.LabelAgent] == ref.Name {
			if err := client.IgnoreNotFound(t.c.Delete(ctx, "Silo", s.Namespace, s.Name, client.SameObject(&s))); err != nil {
				return err
			}
		}
	}
	if home.UID == "" || home.Labels[v1.LabelAgent] != ref.Name {
		return nil
	}
	return t.deleteHome(ctx, &home)
}

// deleteHome deletes an agent's home and what is on it (Kevaso keeps a local volume's data until its
// volume is deleted too). Both wait until the silo is gone.
func (t *Target) deleteHome(ctx context.Context, c *kv1.VolumeClaim) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	volume := c.Status.Volume
	if volume == "" {
		volume = kv1.VolumeName(c.UID)
	}
	for {
		err := client.IgnoreNotFound(t.c.Delete(ctx, "VolumeClaim", c.Namespace, c.Name, client.SameObject(c)))
		if err == nil {
			if err = client.IgnoreNotFound(t.c.Delete(ctx, "Volume", "", volume)); err == nil {
				return nil
			}
			if forbidden(err) { // a limited user (deploy/kevaso/user.yaml)
				return fmt.Errorf("the agent is gone, but its disk stays: you may not delete volumes here. An admin can: kvo delete volume %s", volume)
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the agent is gone, but its disk (volume %s) is still there: %w", volume, err)
		case <-time.After(2 * time.Second):
		}
	}
}

func (t *Target) DefaultSize() v1.Size { return kevasoctl.DefaultSize() }

// Resize changes the Agent; the controller makes its silo again with the new size.
func (t *Target) Resize(ctx context.Context, ref target.AgentRef, size v1.Size) error {
	var u kv1.Unstructured
	if err := t.c.Get(ctx, kevasodef.Resource, ref.Namespace, ref.Name, &u); err != nil {
		return err
	}
	a, err := kevasodef.ToAgent(&u)
	if err != nil {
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
	var silo kv1.Silo
	if err := t.c.Get(ctx, "Silo", ref.Namespace, ref.Name, &silo); err != nil && !client.IsNotFound(err) {
		return err
	} else if err == nil {
		if !kevasoctl.HasHome(&silo) {
			return fmt.Errorf("%s was made before agents could change size: its files are on the disk a new size would replace. Make a new agent instead", ref.Name)
		}
		if err := t.fits(ctx, &silo, now); err != nil {
			return err
		}
	}
	if was, want := v1.Bytes(old.Disk), v1.Bytes(now.Disk); want < was {
		return fmt.Errorf("a disk can't shrink: it has %s", old.Disk)
	} else if want > was {
		var sc kv1.StorageClass
		if err := t.c.Get(ctx, "StorageClass", "", kv1.VolumeLocal, &sc); err != nil && !client.IsNotFound(err) {
			return err
		}
		if !sc.Spec.AllowVolumeExpansion {
			return fmt.Errorf("disks can't grow on %s: its storage class %q doesn't say allowVolumeExpansion: true", t.ref.Name, kv1.VolumeLocal)
		}
	}
	b, err := json.Marshal(a.Spec)
	if err != nil {
		return err
	}
	if u.Fields["spec"], err = kv1.DecodeValue(b); err != nil {
		return err
	}
	return t.c.Update(ctx, &u)
}

// fits refuses a size the silo's host has no room for: Kevaso looks at that only when it places a
// silo, and this one stays where it is.
func (t *Target) fits(ctx context.Context, silo *kv1.Silo, size v1.Size) error {
	if silo.Status.Host == "" {
		return nil
	}
	var host kv1.Host
	if err := t.c.Get(ctx, "Host", "", silo.Status.Host, &host); err != nil {
		return err
	}
	l, err := t.c.List(ctx, "Silo", "")
	if err != nil {
		return err
	}
	want, err := kv1.ResourceList{CPU: kv1.Quantity(size.CPU), Memory: kv1.Quantity(size.Memory)}.Read()
	if err != nil {
		return err
	}
	freeCPU, freeMem := int64(host.Status.Allocatable.CPU)*1000, v1.Bytes(string(host.Status.Allocatable.Memory))
	for _, raw := range l.Items {
		var s kv1.Silo
		if json.Unmarshal(raw, &s) == nil && s.Status.Host == host.Name && s.UID != silo.UID {
			r := s.Spec.Resources.Requested()
			freeCPU, freeMem = freeCPU-r.CPU, freeMem-r.Memory
		}
	}
	if want.CPU > freeCPU || want.Memory > freeMem {
		return fmt.Errorf("%s has no room for that: it can give this agent up to %d CPUs and %d GB of memory", host.Name, max(freeCPU, 0)/1000, max(freeMem, 0)>>30)
	}
	return nil
}

// InstallDefinition installs (or updates) the Agent kind, and the controller: namespace
// ask-shalom, its ServiceAccount, ClusterRole and binding, its silo, and the binary in it.
func (t *Target) InstallDefinition(ctx context.Context) error {
	if err := t.apply(ctx, kevasodef.KindDefinition()); err != nil {
		if forbidden(err) {
			return fmt.Errorf("your sign-in may not install on this cluster: its admin does that once, with deploy/kevaso/setup-user.sh (%w)", err)
		}
		return fmt.Errorf("kind definition: %w", err)
	}
	for _, o := range controllerObjects() {
		if err := t.apply(ctx, o); err != nil {
			return fmt.Errorf("%s %s: %w", o.GetTypeMeta().Kind, o.GetObjectMeta().Name, err)
		}
	}
	// Wait for the controller silo, then put the binary for its host's arch in it.
	var silo kv1.Silo
	deadline := time.Now().Add(5 * time.Minute)
	for {
		if err := t.c.Get(ctx, "Silo", v1.SystemNamespace, kevasodef.ControllerSilo, &silo); err != nil {
			return err
		}
		if silo.Status.Phase == "Running" {
			break
		}
		if silo.Status.Phase == "Failed" || time.Now().After(deadline) {
			return fmt.Errorf("controller silo is %s", dash(silo.Status.Phase))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
	// Every build goes to the dist folder (the controller pushes them into agent silos); the one
	// for this host's arch is also the controller's own binary.
	arch := t.hostArch(ctx, silo.Status.Host)
	dir := os.Getenv(BinDirEnv)
	if dir == "" {
		dir = filepath.Join("deploy", "kevaso", "bin")
	}
	own := filepath.Join(dir, kevasodef.DistName(arch))
	if _, err := os.Stat(own); err != nil {
		return fmt.Errorf("no controller build for linux/%s at %s (run deploy/kevaso/build.sh, or set %s)", arch, own, BinDirEnv)
	}
	changed := false
	for _, a := range []string{"amd64", "arm64"} {
		p := filepath.Join(dir, kevasodef.DistName(a))
		if _, err := os.Stat(p); err != nil {
			continue
		}
		ch, err := kevasoexec.Upload(ctx, t.c, v1.SystemNamespace, kevasodef.ControllerSilo, p, kevasodef.DistDir, kevasodef.DistName(a))
		if err != nil {
			return fmt.Errorf("upload %s build: %w", a, err)
		}
		changed = changed || ch
	}
	ch, err := kevasoexec.Upload(ctx, t.c, v1.SystemNamespace, kevasodef.ControllerSilo, own, kevasodef.BinDir, kevasodef.BinName)
	if err != nil {
		return fmt.Errorf("upload controller: %w", err)
	}
	if changed || ch {
		// New builds: the running controller re-executes itself on SIGHUP.
		_, _ = kevasoexec.Run(ctx, t.c, v1.SystemNamespace, kevasodef.ControllerSilo,
			"sh", "-c", "pkill -HUP -f '^"+kevasodef.BinPath+" controller' || true")
	}
	return nil
}

func forbidden(err error) bool {
	var e *client.Error
	return errors.As(err, &e) && e.Code == http.StatusForbidden
}

func (t *Target) hostArch(ctx context.Context, host string) string {
	var h kv1.Host
	if host != "" && t.c.Get(ctx, "Host", "", host, &h) == nil && h.Status.Arch != "" {
		return h.Status.Arch
	}
	return "amd64"
}

// apply creates obj, or replaces it with this content if it exists (keeping its version).
func (t *Target) apply(ctx context.Context, obj meta.Object) error {
	err := t.c.Create(ctx, obj)
	if err == nil || !client.IsAlreadyExists(err) {
		return err
	}
	tm, m := obj.GetTypeMeta(), obj.GetObjectMeta()
	var cur kv1.Unstructured
	if err := t.c.Get(ctx, tm.Kind, m.Namespace, m.Name, &cur); err != nil {
		return err
	}
	if tm.Kind == "Silo" {
		// The silo is the controller's home: leave a running one alone (an update can restart it).
		return nil
	}
	m.ResourceVersion = cur.ResourceVersion
	return t.c.Update(ctx, obj)
}

func controllerObjects() []meta.Object {
	ns := v1.SystemNamespace
	tm := func(kind string) meta.TypeMeta { return meta.TypeMeta{APIVersion: "kevaso/v1", Kind: kind} }
	return []meta.Object{
		&kv1.Namespace{TypeMeta: tm("Namespace"), ObjectMeta: meta.ObjectMeta{Name: ns}},
		&kv1.ServiceAccount{TypeMeta: tm("ServiceAccount"), ObjectMeta: meta.ObjectMeta{Name: kevasodef.ControllerAccount, Namespace: ns}},
		&kv1.ClusterRole{TypeMeta: tm("ClusterRole"), ObjectMeta: meta.ObjectMeta{Name: kevasodef.ControllerRole},
			Rules: []kv1.PolicyRule{
				{Verbs: []string{"get", "list", "watch"}, Resources: []string{kevasodef.Resource}},
				{Verbs: []string{"update"}, Resources: []string{kevasodef.Resource + "/status"}},
				{Verbs: []string{"get", "list", "watch", "create", "update", "delete"}, Resources: []string{"silos"}},
				{Verbs: []string{"get", "create", "update", "delete"}, Resources: []string{"volumeclaims"}},
			}},
		&kv1.ClusterRoleBinding{TypeMeta: tm("ClusterRoleBinding"), ObjectMeta: meta.ObjectMeta{Name: kevasodef.ControllerRole},
			RoleRef:  kv1.RoleRef{Kind: "ClusterRole", Name: kevasodef.ControllerRole},
			Subjects: []kv1.Subject{{Kind: "ServiceAccount", Name: kevasodef.ControllerAccount, Namespace: ns}}},
		&kv1.Silo{TypeMeta: tm("Silo"), ObjectMeta: meta.ObjectMeta{Name: kevasodef.ControllerSilo, Namespace: ns,
			Labels: map[string]string{"app.kubernetes.io/name": "askshalom-controller"}},
			Spec: kv1.SiloSpec{
				Runtime:        "cloud-hypervisor",
				VM:             &kv1.VMSource{Image: "ubuntu-24.04"},
				Resources:      kv1.Resources{Requests: kv1.ResourceList{CPU: "1", Memory: "1Gi"}},
				ServiceAccount: kevasodef.ControllerAccount,
				Daemons: []kv1.Daemon{{
					Name: kevasodef.ControllerDaemon,
					Run:  kevasodef.WaitAndRun("controller"),
				}},
			}},
	}
}

func daemonState(s *kv1.Silo, name string) string {
	for _, d := range s.Status.Daemons {
		if d.Name == name {
			return d.State
		}
	}
	return ""
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
