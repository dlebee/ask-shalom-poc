// Command k8sdemo drives target/kubernetes end to end against a cluster, the way Shalom will:
// health, install, hosts, create an Agent, wait for Ready, use its sessions, delete it.
//
//	go run ./internal/k8sdemo [-kubeconfig path] [-context name] [-keep]
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
	_ "github.com/dlebee/ask-shalom-poc/target/kubernetes"
)

func main() {
	ref := target.Ref{Name: "kind", Platform: "kubernetes"}
	flag.StringVar(&ref.Config, "kubeconfig", "", "kubeconfig (default: KUBECONFIG or ~/.kube/config)")
	flag.StringVar(&ref.Context, "context", "kind-ask-shalom-poc", "kubeconfig context")
	ns := flag.String("namespace", "demo", "agent namespace (must exist)")
	keep := flag.Bool("keep", false, "leave the agent running")
	flag.Parse()
	ctx := context.Background()

	t, err := target.Open(ctx, ref)
	check(err)

	step("install", func() { check(t.InstallDefinition(ctx)) })
	step("health", func() {
		h, err := t.Health(ctx)
		check(err)
		fmt.Printf("  %+v\n", h)
	})
	step("hosts", func() {
		hosts, err := t.Hosts(ctx)
		check(err)
		for _, h := range hosts {
			fmt.Println(" ", h.Name)
		}
	})

	agent := v1.Agent{
		Metadata: v1.ObjectMeta{Name: "demo-agent", Namespace: *ns},
		Spec:     v1.AgentSpec{Program: v1.ProgramSpec{Kind: "claude"}, Workspace: &v1.Workspace{Size: "1Gi"}},
	}
	ref2 := target.AgentRef{Namespace: *ns, Name: agent.Metadata.Name}
	step("refuse "+v1.SystemNamespace, func() {
		bad := agent
		bad.Metadata.Namespace = v1.SystemNamespace
		_, err := t.CreateAgent(ctx, bad)
		fmt.Println("  refused:", err)
	})
	step("create agent", func() { _, err := t.CreateAgent(ctx, agent); check(err) })
	step("wait for Ready", func() {
		for {
			a, err := t.GetAgent(ctx, ref2)
			check(err)
			if a.Status.Phase == v1.PhaseReady {
				fmt.Printf("  %s on %s, workload %s/%s\n", a.Status.Phase, a.Status.Host, a.Status.Workload.Kind, a.Status.Workload.Name)
				return
			}
			time.Sleep(500 * time.Millisecond)
		}
	})

	var sc target.SessionClient
	step("open sessions (port-forward)", func() { sc, err = t.Sessions(ctx, ref2); check(err) })
	step("start session", func() {
		s, err := sc.Start(ctx, session.StartRequest{Name: "first", Prompt: "hello"})
		check(err)
		fmt.Printf("  %+v\n", s)
	})
	step("send", func() { check(sc.Send(ctx, "first", "how are you?")) })
	step("output", func() {
		out, err := sc.Output(ctx, "first", 10)
		check(err)
		for _, l := range out.Lines {
			fmt.Println("  |", l)
		}
	})
	step("list (x10, through the open tunnel)", func() {
		for range 10 {
			_, err := sc.List(ctx)
			check(err)
		}
	})
	step("panes", func() {
		p, err := sc.Panes(ctx)
		check(err)
		fmt.Printf("  %+v\n", p)
	})
	check(sc.Close())

	if *keep {
		return
	}
	step("delete agent", func() { check(t.DeleteAgent(ctx, ref2)) })
}

func step(name string, f func()) {
	start := time.Now()
	f()
	fmt.Printf("%-40s %v\n", name, time.Since(start).Round(time.Millisecond))
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
