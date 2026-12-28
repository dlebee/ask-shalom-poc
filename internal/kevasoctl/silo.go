package kevasoctl

import (
	"encoding/json"
	"strings"

	"kevaso.com/core/api/meta"
	kv1 "kevaso.com/core/api/v1"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/internal/kevasodef"
	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/session"
)

// Defaults for an agent's silo. POC values: enough for one coding agent with a few sessions.
var (
	DefaultCPU    = "2"
	DefaultMemory = "4Gi"
	DefaultDisk   = "20Gi"
)

// HostnameLabel is the label Kevaso keeps on every Host with its name.
const HostnameLabel = "kevaso.com/hostname"

// SiloFor is the silo an Agent runs in: same name and namespace, labelled with the agent,
// placement from spec.placement, the program's image and install steps, and the session service
// as a daemon.
func SiloFor(a v1.Agent, uid string, sha map[string]string) *kv1.Silo {
	image, install := "", []string(nil)
	if p, ok := program.Get(a.Spec.Program.Kind); ok {
		image, install = p.Image(a.Spec.Program), p.Install()
	}
	s := &kv1.Silo{
		TypeMeta: meta.TypeMeta{APIVersion: "kevaso/v1", Kind: "Silo"},
		ObjectMeta: meta.ObjectMeta{
			Name:      a.Metadata.Name,
			Namespace: a.Metadata.Namespace,
			Labels:    map[string]string{v1.LabelAgent: a.Metadata.Name},
			OwnerReferences: []meta.OwnerReference{{
				APIVersion: v1.APIVersion, Kind: v1.Kind, Name: a.Metadata.Name, UID: uid, Controller: true,
			}},
		},
	}
	sp := &s.Spec
	// A built-in OS image (or none) boots a VM, and the program's Install steps put the program
	// in it. Only an image on a registry Kevaso can pull (a host with a dot, e.g. ghcr.io/...) runs
	// on openshell-container; the POC's local images (ask-shalom/agent-claude:poc) aren't on one.
	if image == "" || kv1.BuiltinImage(image) || !pullable(image) {
		if image == "" || !kv1.BuiltinImage(image) {
			image = "ubuntu-24.04"
		}
		sp.Runtime = "cloud-hypervisor"
		sp.VM = &kv1.VMSource{Image: image}
		sp.Disk = kv1.Disk{Size: DefaultDisk}
		if a.Spec.Workspace != nil && a.Spec.Workspace.Size != "" {
			sp.Disk.Size = a.Spec.Workspace.Size
		}
	} else {
		sp.Runtime = "openshell-container"
		sp.Container = &kv1.ContainerSource{Image: image}
	}
	sp.Resources = kv1.Resources{Requests: kv1.ResourceList{CPU: kv1.Quantity(DefaultCPU), Memory: kv1.Quantity(DefaultMemory)}}
	if p := a.Spec.Placement; p != nil {
		sel := map[string]string{}
		for k, v := range p.Selector {
			sel[k] = v
		}
		if p.Host != "" {
			sel[HostnameLabel] = p.Host
		}
		if len(sel) > 0 {
			sp.Placement.HostSelector = sel
		}
	}
	in := &kv1.Init{Timeout: "20m"}
	for i, cmd := range install {
		// Ubuntu's needrestart, after an apt install, waits for services that wait for this first boot.
		cmd = "export DEBIAN_FRONTEND=noninteractive NEEDRESTART_SUSPEND=1\n" + cmd
		in.Steps = append(in.Steps, kv1.InitStep{Name: "install-" + itoa(i+1), Shell: "bash", Run: cmd})
	}
	if w := a.Spec.Workspace; w != nil && len(w.Repos) > 0 {
		script, err := v1.CloneScript("/root/work", w.Repos)
		if err != nil {
			// SiloFor has no error path: the step fails with the reason, which the silo shows.
			script = "echo " + shq("spec.workspace.repos: "+err.Error()) + " >&2; exit 1\n"
		}
		in.Steps = append(in.Steps, kv1.InitStep{Name: "clone-repos", Shell: "bash", Run: script})
	}
	if len(in.Steps) > 0 {
		sp.Init = in
	}
	// Kevaso env vars come from secrets only, so the session service's settings (images/README.md)
	// go on the daemon's line. It runs as root in the VM; the program's login and the sessions'
	// work folder are on the silo's disk.
	specJSON, _ := json.Marshal(a.Spec)
	env := "HOME=/root" +
		" ASK_SHALOM_MODE=kevaso" +
		" ASK_SHALOM_AGENT=" + shq(string(specJSON)) +
		" ASK_SHALOM_LISTEN=127.0.0.1:" + itoa(session.Port) +
		" ASK_SHALOM_TMUX_SOCKET=/run/ask-shalom/tmux.sock" +
		" ASK_SHALOM_WORKDIR=/root/work"
	for _, r := range a.Spec.Secrets {
		sp.Secrets = append(sp.Secrets, siloSecret(r))
	}
	// The login made in the app: written into the silo as soon as the secret exists.
	sp.Secrets = append(sp.Secrets, kv1.SiloSecret{Name: v1.LoginSecret(a.Metadata.Name), Deliver: kv1.DeliverFile, Path: session.LoginDir})
	sp.Daemons = []kv1.Daemon{{
		Name: kevasodef.SessionDaemon,
		Run:  "export " + env + "\nmkdir -p /run/ask-shalom\n" + kevasodef.BootAndRun(sha, "session"),
	}}
	// The boot port, open to the controller silo only, for the push of the binary.
	sp.Ports = []kv1.SiloPort{{Name: kevasodef.BootPortName, Port: kevasodef.BootPort}}
	sp.Services = []kv1.SiloService{{Ports: []kv1.ServicePort{{
		Port: kevasodef.BootPortName, AllowFrom: []string{v1.SystemNamespace + "/" + kevasodef.ControllerSilo},
	}}}}
	sp.Panes = &kv1.PaneConfig{Allow: []string{"status"}, MaxPanes: 16}
	return s
}

// siloSecret maps a SecretRef to Kevaso's delivery: an API key goes through the proxy (the agent
// never sees it, E016); everything else is a file under /run/secrets.
func siloSecret(r v1.SecretRef) kv1.SiloSecret {
	s := kv1.SiloSecret{Name: r.Name, Key: r.Key, Deliver: "file"}
	if host, ok := strings.CutPrefix(r.Use, "api-key:"); ok && r.Key != "" {
		s.Deliver = "proxy"
		s.To = &kv1.InjectTarget{Host: host}
	}
	return s
}

// pullable says whether an image reference names a registry host (a first part with a dot or a
// port), so a runtime elsewhere can pull it.
func pullable(image string) bool {
	first, _, ok := strings.Cut(image, "/")
	return ok && (strings.ContainsAny(first, ".:") || first == "localhost")
}

// shq quotes s for sh.
func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}
