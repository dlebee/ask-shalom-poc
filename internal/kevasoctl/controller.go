// Package kevasoctl is the Agent controller on Kevaso: for each Agent it keeps one silo (labelled
// askshalom.ai/agent=NAME), puts the session service binary in it, writes the Agent's status, and
// deletes the silo when the Agent goes (Kevaso does not cascade owner references, E013).
package kevasoctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"kevaso.com/core/api/client"
	"kevaso.com/core/api/informer"
	kv1 "kevaso.com/core/api/v1"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/internal/kevasodef"
	"github.com/dlebee/ask-shalom-poc/internal/kevasoexec"
	"github.com/dlebee/ask-shalom-poc/internal/sessionstatus"
)

type Controller struct {
	C *client.Client
	// Dist maps Go arch to the local path of the build pushed into agent silos of that arch.
	Dist map[string]string

	sha map[string]string // Go arch -> sha256 of Dist's file

	agents, silos *informer.Informer
}

func (r *Controller) Run(ctx context.Context) {
	r.sha = map[string]string{}
	for arch, p := range r.Dist {
		sum, err := kevasoexec.FileSHA(p)
		if err != nil {
			log.Printf("controller: build for %s: %v", arch, err)
			continue
		}
		r.sha[arch] = sum
	}
	r.agents = informer.New(r.C, kevasodef.Resource)
	r.silos = informer.New(r.C, "silos")
	q := newQueue()
	r.agents.AddHandler(q.add)
	r.silos.AddHandler(func(k informer.Key) {
		// A silo's changes wake its agent. A silo that is gone maps by its own name (silo name =
		// agent name), so its agent, if any, makes a new one.
		if o, ok := r.silos.Get(k.Namespace, k.Name); ok {
			if name := o.GetObjectMeta().Labels[v1.LabelAgent]; name != "" {
				q.add(informer.Key{Namespace: k.Namespace, Name: name})
			}
			return
		}
		q.add(k)
	})
	go r.agents.Run(ctx)
	go r.silos.Run(ctx)
	if !r.agents.WaitSynced(ctx) || !r.silos.WaitSynced(ctx) {
		return
	}
	log.Printf("controller: caches synced: %d agents, %d silos", len(r.agents.List()), len(r.silos.List()))
	go r.sweep(ctx)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				k, ok := q.next()
				if !ok {
					return
				}
				res, err := r.reconcile(ctx, k)
				if client.IsConflict(err) {
					// A status write from a cache behind the latest version: look again soon.
					res, err = result{RequeueAfter: 300 * time.Millisecond}, nil
				}
				retry := q.done(ctx, k, res, err)
				if err != nil {
					log.Printf("agent %s/%s: %v (again in %s)", k.Namespace, k.Name, err, retry)
				}
			}
		}()
	}
	<-ctx.Done()
	q.stop()
	wg.Wait()
}

// sweep deletes silos labelled with an agent that no longer exists, now and then: a delete the
// controller missed while it was down (the informer only tells it about keys it has seen).
func (r *Controller) sweep(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if !r.agents.Synced() || !r.silos.Synced() {
			continue
		}
		for _, o := range r.silos.List() {
			m := o.GetObjectMeta()
			name := m.Labels[v1.LabelAgent]
			if name == "" {
				continue
			}
			if _, ok := r.agents.Get(m.Namespace, name); !ok {
				log.Printf("sweep: silo %s/%s has no agent %s: deleting", m.Namespace, m.Name, name)
				_ = client.IgnoreNotFound(r.C.Delete(ctx, "Silo", m.Namespace, m.Name, client.SameObject(o)))
			}
		}
	}
}

func (r *Controller) reconcile(ctx context.Context, key informer.Key) (result, error) {
	obj, ok := r.agents.Get(key.Namespace, key.Name)
	if !ok {
		return result{}, r.deleteSilos(ctx, key)
	}
	u, ok := obj.(*kv1.Unstructured)
	if !ok {
		return result{}, fmt.Errorf("agent decoded as %T", obj)
	}
	if u.DeletionTimestamp != nil {
		return result{}, r.deleteSilos(ctx, key)
	}
	a, err := kevasodef.ToAgent(u)
	if err != nil {
		return result{}, err
	}
	if key.Namespace == v1.SystemNamespace {
		return result{}, r.setStatus(ctx, u, a, v1.AgentStatus{Phase: v1.PhaseFailed,
			Message: "agents may not live in namespace " + v1.SystemNamespace})
	}

	var silo *kv1.Silo
	if o, ok := r.silos.Get(key.Namespace, key.Name); ok {
		silo, _ = o.(*kv1.Silo)
	}
	if silo != nil && silo.Labels[v1.LabelAgent] != key.Name {
		return result{}, r.setStatus(ctx, u, a, v1.AgentStatus{Phase: v1.PhaseFailed,
			Message: "silo " + key.Name + " exists and is not this agent's"})
	}
	if silo == nil {
		if wait, err := r.home(ctx, a, u.UID); err != nil || wait {
			msg := "waiting for the disk of the agent that had this name to go"
			if err != nil {
				msg = "its disk: " + err.Error()
			}
			_ = r.setStatus(ctx, u, a, v1.AgentStatus{Phase: v1.PhasePending, Message: msg})
			return result{RequeueAfter: 3 * time.Second}, err
		}
		silo = SiloFor(a, u.UID, r.sha, true)
		if err := r.C.Create(ctx, silo); err != nil && !client.IsAlreadyExists(err) {
			_ = r.setStatus(ctx, u, a, v1.AgentStatus{Phase: v1.PhaseFailed, Message: "create silo: " + err.Error()})
			return result{}, err
		}
		log.Printf("agent %s/%s: silo created", key.Namespace, key.Name)
	}

	want := SiloFor(a, u.UID, r.sha, HasHome(silo))
	if next := resized(silo, want, time.Now()); next != nil {
		if err := r.C.Update(ctx, next); err != nil {
			return result{}, err
		}
		log.Printf("agent %s/%s: made again with %s", key.Namespace, key.Name, a.Spec.Size().Or(DefaultSize()))
		return result{RequeueAfter: 3 * time.Second}, r.setStatus(ctx, u, a, v1.AgentStatus{
			Phase: v1.PhasePending, Message: "starting again with its new size", Workload: a.Status.Workload,
			Host: silo.Status.Host, Login: a.Status.Login, Sessions: a.Status.Sessions,
		})
	}

	st := v1.AgentStatus{
		Phase:    v1.PhasePending,
		Workload: &v1.WorkloadRef{Kind: "Silo", Name: silo.Name},
		Host:     silo.Status.Host,
		Login:    a.Status.Login,
		Sessions: a.Status.Sessions,
	}
	switch silo.Status.Phase {
	case "Running":
	case "Failed":
		st.Phase, st.Message = v1.PhaseFailed, "silo failed: "+condMessage(silo)
		return result{RequeueAfter: 30 * time.Second}, r.setStatus(ctx, u, a, st)
	default:
		st.Message = "silo " + orDash(silo.Status.Phase)
		return result{RequeueAfter: 10 * time.Second}, r.setStatus(ctx, u, a, st)
	}

	if HasHome(silo) {
		if again, err := r.growHome(ctx, a, silo); err != nil {
			log.Printf("agent %s/%s: growing its disk: %v", key.Namespace, key.Name, err)
		} else if again {
			st.Message = "starting again with its new disk size"
			return result{RequeueAfter: 3 * time.Second}, r.setStatus(ctx, u, a, st)
		}
	}
	if next := updated(silo, want); next != nil {
		// A new build or spec: the session service starts again, and its sessions with it (they keep
		// their conversations), so not while one is working.
		if slices.ContainsFunc(a.Status.Sessions, func(s v1.SessionBrief) bool { return s.State == v1.SessionRunning }) {
			log.Printf("agent %s/%s: an update waits for its sessions", key.Namespace, key.Name)
		} else {
			if err := r.C.Update(ctx, next); err != nil {
				return result{}, err
			}
			log.Printf("agent %s/%s: silo updated", key.Namespace, key.Name)
			// Kevaso starts a daemon with its new command only once the old one ends.
			r.restart(ctx, silo)
			return result{RequeueAfter: 3 * time.Second}, nil
		}
	}

	ds := daemon(silo, kevasodef.SessionDaemon)
	if ds == nil || ds.State != "Running" {
		st.Message = "session service " + orDash(stateOf(ds))
		return result{RequeueAfter: 5 * time.Second}, r.setStatus(ctx, u, a, st)
	}
	running, err := r.push(ctx, silo)
	if err != nil {
		st.Message = "push session service: " + err.Error()
		_ = r.setStatus(ctx, u, a, st)
		return result{}, err
	}
	if !running {
		st.Message = "session service starting"
		return result{RequeueAfter: 2 * time.Second}, r.setStatus(ctx, u, a, st)
	}
	// Ready: the binary runs the session service. Its status listener shares the boot port (open
	// to this silo only) and gives login and session states; a failed read keeps the last ones.
	st.Phase, st.Message = v1.PhaseReady, ""
	if got, err := sessionstatus.Get(ctx, net.JoinHostPort(silo.Status.SiloIP, strconv.Itoa(kevasodef.BootPort))); err == nil {
		sessionstatus.Apply(got, &st)
	} else {
		log.Printf("agent %s/%s: session status: %v", key.Namespace, key.Name, err)
	}
	return result{RequeueAfter: 10 * time.Second}, r.setStatus(ctx, u, a, st)
}

// updated is the silo with what want changes and a silo takes while it runs: its session service (build
// and spec) and its secrets. nil when there is nothing to change.
func updated(silo, want *kv1.Silo) *kv1.Silo {
	if reflect.DeepEqual(silo.Spec.Daemons, want.Spec.Daemons) && reflect.DeepEqual(silo.Spec.Secrets, want.Spec.Secrets) {
		return nil
	}
	next := *silo
	next.Spec.Daemons, next.Spec.Secrets = want.Spec.Daemons, want.Spec.Secrets
	return &next
}

// resized is the silo with want's CPU and memory; nil when it has them, or has no home volume. A VM
// gets its size when it is made, so its own disk is made again too (spec.reset); the volume stays.
func resized(silo, want *kv1.Silo, now time.Time) *kv1.Silo {
	if !HasHome(silo) || reflect.DeepEqual(silo.Spec.Resources, want.Spec.Resources) {
		return nil
	}
	next := *silo
	next.Spec.Resources, next.Spec.Daemons, next.Spec.Secrets = want.Spec.Resources, want.Spec.Daemons, want.Spec.Secrets
	next.Spec.Reset = now.UTC().Format(time.RFC3339Nano)
	return &next
}

// home makes the claim for a new agent's home. wait: one of an earlier agent with this name is there.
func (r *Controller) home(ctx context.Context, a v1.Agent, uid string) (wait bool, err error) {
	want := ClaimFor(a, uid)
	err = r.C.Create(ctx, want)
	if err == nil || !client.IsAlreadyExists(err) {
		return false, err
	}
	var cur kv1.VolumeClaim
	if err := r.C.Get(ctx, "VolumeClaim", want.Namespace, want.Name, &cur); err != nil {
		return true, client.IgnoreNotFound(err)
	}
	if cur.Labels[v1.LabelAgent] != a.Metadata.Name {
		return false, fmt.Errorf("volume claim %s exists and is not this agent's", want.Name)
	}
	if len(cur.OwnerReferences) == 1 && cur.OwnerReferences[0].UID == uid {
		return false, nil
	}
	return true, client.IgnoreNotFound(r.C.Delete(ctx, "VolumeClaim", cur.Namespace, cur.Name, client.SameObject(&cur)))
}

// growHome asks for a bigger home when the spec does, and starts the silo again once its volume has
// grown and only its filesystem is left to do (at boot).
func (r *Controller) growHome(ctx context.Context, a v1.Agent, silo *kv1.Silo) (again bool, err error) {
	var c kv1.VolumeClaim
	if err := r.C.Get(ctx, "VolumeClaim", silo.Namespace, HomeClaim(a.Metadata.Name), &c); err != nil {
		return false, err
	}
	want := a.Spec.Size().Or(DefaultSize()).Disk
	if v1.Bytes(want) > v1.Bytes(c.Spec.Size) {
		c.Spec.Size = want
		return false, r.C.Update(ctx, &c)
	}
	stamp := "home-" + c.Spec.Size
	if c.Status.ResizeNote == "" || silo.Spec.Restart == stamp {
		return false, nil
	}
	next := *silo
	next.Spec.Restart = stamp
	return true, r.C.Update(ctx, &next)
}

// HeaderBinary is sent by the running binary on the boot port with its own sha256; the one-shot
// receiver sends none.
const HeaderBinary = "Askshalom-Binary"

// push asks the silo's boot port what runs there. The binary answers with its sha256 (done); the
// receiver answers without one, and gets the build for the machine it names. Returns whether the
// binary runs.
func (r *Controller) push(ctx context.Context, silo *kv1.Silo) (bool, error) {
	if silo.Status.SiloIP == "" {
		return false, fmt.Errorf("silo has no IP yet")
	}
	base := fmt.Sprintf("http://%s:%d", silo.Status.SiloIP, kevasodef.BootPort)
	hc := &http.Client{Timeout: 60 * time.Second}
	ctx5, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx5, http.MethodGet, base+"/arch", nil)
	resp, err := hc.Do(req)
	if err != nil {
		if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) {
			return false, nil // nothing listens yet, or the receiver just handed over to the binary
		}
		return false, err
	}
	machine, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	resp.Body.Close()
	arch := kevasodef.GoArch(strings.TrimSpace(string(machine)))
	if sum := resp.Header.Get(HeaderBinary); sum != "" {
		if sum != r.sha[arch] {
			log.Printf("silo %s/%s runs another build (%.12s)", silo.Namespace, silo.Name, sum)
			if len(silo.Spec.Daemons) == 1 && strings.Contains(silo.Spec.Daemons[0].Run, r.sha[arch]) {
				r.restart(ctx, silo) // it was told to change, and hasn't
			}
		}
		return true, nil
	}
	path, ok := r.Dist[arch]
	if !ok {
		return false, fmt.Errorf("no build for %s", arch)
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return false, err
	}
	req, _ = http.NewRequestWithContext(ctx, http.MethodPut, base+"/bin", f)
	req.ContentLength = fi.Size()
	resp, err = hc.Do(req)
	if err != nil {
		return false, err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return false, fmt.Errorf("receiver said %s", resp.Status)
	}
	log.Printf("silo %s/%s: session service binary (%s) pushed", silo.Namespace, silo.Name, arch)
	return false, nil
}

// RouteRestart on the boot port ends the session service; its daemon starts it again. The sessions run
// in their own tmux server, which stays.
const RouteRestart = "/restart"

func (r *Controller) restart(ctx context.Context, silo *kv1.Silo) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("http://%s:%d%s", silo.Status.SiloIP, kevasodef.BootPort, RouteRestart), nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("silo %s/%s: restart: %v", silo.Namespace, silo.Name, err)
		return
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		log.Printf("silo %s/%s: restart: %s", silo.Namespace, silo.Name, resp.Status)
	}
}

func (r *Controller) deleteSilos(ctx context.Context, key informer.Key) error {
	for _, o := range r.silos.List() {
		m := o.GetObjectMeta()
		if m.Namespace == key.Namespace && m.Labels[v1.LabelAgent] == key.Name {
			log.Printf("agent %s/%s gone: deleting silo %s", key.Namespace, key.Name, m.Name)
			if err := client.IgnoreNotFound(r.C.Delete(ctx, "Silo", m.Namespace, m.Name, client.SameObject(o))); err != nil {
				return err
			}
		}
	}
	var c kv1.VolumeClaim
	if err := r.C.Get(ctx, "VolumeClaim", key.Namespace, HomeClaim(key.Name), &c); err != nil {
		return client.IgnoreNotFound(err)
	}
	if c.Labels[v1.LabelAgent] != key.Name {
		return nil
	}
	return client.IgnoreNotFound(r.C.Delete(ctx, "VolumeClaim", c.Namespace, c.Name, client.SameObject(&c))) // tried again while the silo uses it
}

// setStatus writes status if it changed (Updated aside).
func (r *Controller) setStatus(ctx context.Context, u *kv1.Unstructured, a v1.Agent, st v1.AgentStatus) error {
	old := a.Status
	old.Updated, st.Updated = nil, nil
	if reflect.DeepEqual(normal(old), normal(st)) {
		return nil
	}
	now := time.Now().UTC().Truncate(time.Second)
	st.Updated = &now
	cp := *u
	cp.Fields = map[string]any{}
	for k, v := range u.Fields {
		cp.Fields[k] = v
	}
	if err := kevasodef.SetStatus(&cp, st); err != nil {
		return err
	}
	return r.C.UpdateStatus(ctx, &cp)
}

// normal is a status through JSON, so nil and empty compare equal.
func normal(st v1.AgentStatus) map[string]any {
	b, _ := json.Marshal(st)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if l, ok := m["login"].(map[string]any); ok {
		delete(l, "checked")
	}
	return m
}

func daemon(s *kv1.Silo, name string) *kv1.DaemonStatus {
	for i := range s.Status.Daemons {
		if s.Status.Daemons[i].Name == name {
			return &s.Status.Daemons[i]
		}
	}
	return nil
}

func stateOf(d *kv1.DaemonStatus) string {
	if d == nil {
		return ""
	}
	return d.State
}

func condMessage(s *kv1.Silo) string {
	for _, c := range s.Status.Conditions {
		if c.Message != "" {
			return c.Message
		}
	}
	return "no reason given"
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
