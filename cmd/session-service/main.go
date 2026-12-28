// ask-shalom-session: the session service of one agent, and its tmux keeper.
//
//	ask-shalom-session serve    the HTTP service on localhost:7717 (Kevaso silo daemon, sidecar, local)
//	ask-shalom-session keeper   keeps the agent's tmux server (Kubernetes agent container)
//
// Environment:
//
//	ASK_SHALOM_AGENT        the Agent spec as JSON (api/v1 AgentSpec), or
//	ASK_SHALOM_AGENT_FILE   a file holding it; else
//	ASK_SHALOM_PROGRAM      just the program kind (claude, grok, standin)
//	ASK_SHALOM_MODE         kevaso (own tmux, push panes to the silo), sidecar (agent's tmux, serve
//	                        panes), local (own tmux, serve panes; default)
//	ASK_SHALOM_TMUX_SOCKET  the tmux socket (default /run/ask-shalom/tmux.sock)
//	ASK_SHALOM_LISTEN       listen address (default 127.0.0.1:7717)
//	ASK_SHALOM_WORKDIR      where sessions start (default $HOME/work)
//	ASK_SHALOM_STATUS_LISTEN  optional second listener serving only GET /v1/status (login and
//	                        session states) for the platform's controller, e.g. 0.0.0.0:7719
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/program"
	_ "github.com/dlebee/ask-shalom-poc/program/claude"
	_ "github.com/dlebee/ask-shalom-poc/program/grok"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/session/service"
	_ "github.com/dlebee/ask-shalom-poc/session/service/standin"
)

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	tm := service.Tmux{Socket: env("ASK_SHALOM_TMUX_SOCKET", "/run/ask-shalom/tmux.sock")}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	switch cmd {
	case "serve":
		err = serve(ctx, tm)
	case "keeper":
		err = keeper(ctx, tm)
	default:
		err = fmt.Errorf("usage: ask-shalom-session serve|keeper")
	}
	if err != nil {
		log.Fatal(err)
	}
}

func serve(ctx context.Context, tm service.Tmux) error {
	spec, err := agentSpec()
	if err != nil {
		return err
	}
	prog, ok := program.Get(spec.Program.Kind)
	if !ok {
		return fmt.Errorf("unknown program %q (have %v)", spec.Program.Kind, program.Kinds())
	}
	mode := env("ASK_SHALOM_MODE", "local")
	cfg := service.Config{Spec: spec, Program: prog, Tmux: tm, Workdir: os.Getenv("ASK_SHALOM_WORKDIR")}
	switch mode {
	case "kevaso":
		cfg.OwnServer, cfg.Panes = true, service.NewKevasoFromEnv()
		go service.KeepLogin(ctx, tm, session.LoginDir, prog.Login())
	case "sidecar":
		cfg.OwnServer = false
	case "local":
		cfg.OwnServer = true
	default:
		return fmt.Errorf("ASK_SHALOM_MODE %q: want kevaso, sidecar or local", mode)
	}
	svc, err := service.New(cfg)
	if err != nil {
		return err
	}
	if cfg.OwnServer {
		ready := make(chan struct{})
		work := env("ASK_SHALOM_WORKDIR", os.Getenv("HOME")+"/work")
		if err := os.MkdirAll(work, 0o755); err != nil {
			return err
		}
		go service.KeepSessions(ctx, tm, prog, spec.Program, work, ready)
		<-ready
	}
	go svc.Run(ctx)
	addr := env("ASK_SHALOM_LISTEN", "127.0.0.1:"+strconv.Itoa(session.Port))
	srv := &http.Server{Addr: addr, Handler: svc.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { <-ctx.Done(); _ = srv.Shutdown(context.Background()) }()
	if sa := os.Getenv("ASK_SHALOM_STATUS_LISTEN"); sa != "" {
		go func() {
			mux := http.NewServeMux()
			mux.HandleFunc("GET "+session.RouteStatus, svc.ServeStatus)
			log.Printf("status listener on %s: %v", sa, http.ListenAndServe(sa, mux))
		}()
	}
	log.Printf("session service: program %s, mode %s, listening on %s", prog.Kind(), mode, addr)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return nil
}

// keeper starts the tmux server and keeps it up: on Kubernetes it is the agent container's command,
// so sessions run there while the sidecar drives them through the socket.
func keeper(ctx context.Context, tm service.Tmux) error {
	if err := os.MkdirAll(env("ASK_SHALOM_WORKDIR", os.Getenv("HOME")+"/work"), 0o755); err != nil {
		return err
	}
	spec, err := agentSpec()
	if err != nil {
		return err
	}
	prog, ok := program.Get(spec.Program.Kind)
	if !ok {
		return fmt.Errorf("unknown program %q (have %v)", spec.Program.Kind, program.Kinds())
	}
	work := env("ASK_SHALOM_WORKDIR", os.Getenv("HOME")+"/work")
	service.Prepare(prog, work)
	go service.KeepLogin(ctx, tm, session.LoginDir, prog.Login())
	service.KeepSessions(ctx, tm, prog, spec.Program, work, nil)
	return nil
}

func agentSpec() (v1.AgentSpec, error) {
	var spec v1.AgentSpec
	raw := []byte(os.Getenv("ASK_SHALOM_AGENT"))
	if f := os.Getenv("ASK_SHALOM_AGENT_FILE"); len(raw) == 0 && f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			return spec, err
		}
		raw = b
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &spec); err != nil {
			return spec, fmt.Errorf("agent spec: %w", err)
		}
	}
	if k := os.Getenv("ASK_SHALOM_PROGRAM"); k != "" && spec.Program.Kind == "" {
		spec.Program.Kind = k
	}
	if spec.Program.Kind == "" {
		return spec, fmt.Errorf("no program: set ASK_SHALOM_AGENT, ASK_SHALOM_AGENT_FILE or ASK_SHALOM_PROGRAM")
	}
	return spec, nil
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
