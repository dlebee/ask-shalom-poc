// kevasoe2e drives target/kevaso end to end on one Kevaso cluster, through the target interface
// only: health, install, hosts, create an agent, wait for Ready, use its session service, delete
// it and wait for its silo to go. POC tool; the cluster comes from KVO_CONFIG (and KVO_CONTEXT).
//
//	go run ./internal/kevasoe2e [-ns NS] [-name NAME] [-host HOST] [-keep] [-skip-install]
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
	"github.com/dlebee/ask-shalom-poc/target/kevaso"
)

func main() {
	ns := flag.String("ns", "shalom-e2e", "namespace for the agent (must exist)")
	name := flag.String("name", "e2e", "agent name")
	host := flag.String("host", "", "place on this host")
	keep := flag.Bool("keep", false, "leave the agent running")
	skipInstall := flag.Bool("skip-install", false, "don't run InstallDefinition")
	flag.Parse()
	log.SetFlags(log.Ltime | log.Lmicroseconds)
	ctx := context.Background()

	ref := target.Ref{Name: "personal", Platform: kevaso.Platform, Config: os.Getenv("KVO_CONFIG"), Context: os.Getenv("KVO_CONTEXT")}
	t, err := target.Open(ctx, ref)
	must(err)

	h, err := t.Health(ctx)
	must(err)
	log.Printf("health: %+v", h)
	if !*skipInstall {
		t0 := time.Now()
		must(t.InstallDefinition(ctx))
		log.Printf("install: %s", time.Since(t0).Round(time.Millisecond))
		for i := 0; i < 40; i++ {
			if h, _ = t.Health(ctx); h.ControllerState == "healthy" {
				break
			}
			time.Sleep(3 * time.Second)
		}
		log.Printf("health: %+v", h)
	}
	hosts, err := t.Hosts(ctx)
	must(err)
	for _, x := range hosts {
		log.Printf("host %s %v", x.Name, x.Labels)
	}

	// Refused: the system namespace.
	_, err = t.CreateAgent(ctx, v1.Agent{Metadata: v1.ObjectMeta{Name: "nope", Namespace: v1.SystemNamespace},
		Spec: v1.AgentSpec{Program: v1.ProgramSpec{Kind: "claude"}}})
	log.Printf("create in %s: %v", v1.SystemNamespace, err)

	a := v1.Agent{Metadata: v1.ObjectMeta{Name: *name, Namespace: *ns},
		Spec: v1.AgentSpec{Program: v1.ProgramSpec{Kind: "claude", Claude: &v1.ClaudeOptions{Model: "claude-sonnet-5-6"}}}}
	if *host != "" {
		a.Spec.Placement = &v1.Placement{Host: *host}
	}
	t0 := time.Now()
	_, err = t.CreateAgent(ctx, a)
	must(err)
	aref := target.AgentRef{Namespace: *ns, Name: *name}
	var got v1.Agent
	for {
		got, err = t.GetAgent(ctx, aref)
		must(err)
		if got.Status.Phase == v1.PhaseReady {
			break
		}
		if time.Since(t0) > 10*time.Minute {
			log.Fatalf("not Ready after 10m: %+v", got.Status)
		}
		log.Printf("  %s %s", got.Status.Phase, got.Status.Message)
		time.Sleep(3 * time.Second)
	}
	log.Printf("Ready in %s on %s (workload %+v, login %+v)", time.Since(t0).Round(time.Second), got.Status.Host, got.Status.Workload, got.Status.Login)

	list, err := t.ListAgents(ctx, "")
	must(err)
	log.Printf("agents in all namespaces: %d", len(list))

	sc, err := t.Sessions(ctx, aref)
	must(err)
	timed := func(what string, f func() error) {
		t0 := time.Now()
		err := f()
		log.Printf("  %-22s %6s  err=%v", what, time.Since(t0).Round(time.Millisecond), err)
	}
	timed("list (first, dials)", func() error { _, err := sc.List(ctx); return err })
	timed("list (kept conn)", func() error { _, err := sc.List(ctx); return err })
	timed("start main", func() error {
		_, err := sc.Start(ctx, session.StartRequest{Name: "main", Prompt: "hello"})
		return err
	})
	timed("send", func() error { return sc.Send(ctx, "main", "build it") })
	var out session.Output
	timed("output", func() error { var err error; out, err = sc.Output(ctx, "main", 10); return err })
	log.Printf("  output: %q", out.Lines)
	var ss []session.Session
	timed("list", func() error { var err error; ss, err = sc.List(ctx); return err })
	log.Printf("  sessions: %+v", ss)
	timed("panes", func() error { _, err := sc.Panes(ctx); return err })
	_ = sc.Close()

	if *keep {
		log.Printf("kept agent %s/%s", *ns, *name)
		return
	}
	t0 = time.Now()
	must(t.DeleteAgent(ctx, aref))
	kt := t.(*kevaso.Target)
	for {
		l, err := kt.Client().List(ctx, "Silo", *ns)
		must(err)
		if len(l.Items) == 0 {
			break
		}
		time.Sleep(2 * time.Second)
	}
	log.Printf("deleted, silo gone in %s", time.Since(t0).Round(time.Second))
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		os.Exit(1)
	}
}
