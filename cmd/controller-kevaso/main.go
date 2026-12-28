// controller-kevaso is Ask Shalom's one binary on Kevaso:
//
//	controller-kevaso controller     the Agent controller (in a silo in namespace ask-shalom)
//	controller-kevaso session        the agent's session service (session/service) on 127.0.0.1:7717,
//	                                 and its status on the boot port, in an agent silo
//	controller-kevaso session-stub   a stand-in session service on 127.0.0.1:7717 in an agent
//	controller-kevaso relay ADDR     inside a silo: stdin/stdout <-> a TCP connection to ADDR
//	controller-kevaso definition     print the Agent KindDefinition (JSON, which kvo apply reads)
//
// The controller reads its identity from the silo (spec.serviceAccount). Outside a silo, for
// development, it uses KVO_CONFIG (and KVO_CONTEXT).
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"kevaso.com/core/api/client"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/internal/kevasoctl"
	"github.com/dlebee/ask-shalom-poc/internal/kevasodef"
	"github.com/dlebee/ask-shalom-poc/internal/kevasoexec"
	"github.com/dlebee/ask-shalom-poc/internal/kevasostub"
	"github.com/dlebee/ask-shalom-poc/program"
	_ "github.com/dlebee/ask-shalom-poc/program/claude"
	_ "github.com/dlebee/ask-shalom-poc/program/grok"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/session/service"
	_ "github.com/dlebee/ask-shalom-poc/session/service/standin"
	"github.com/dlebee/ask-shalom-poc/target/kevaso"
)

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	cmd := "controller"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "controller":
		err = runController()
	case "session":
		err = runSession()
	case "session-stub":
		addr := os.Getenv("ASKSHALOM_SESSION_ADDR")
		if addr == "" {
			addr = fmt.Sprintf("127.0.0.1:%d", session.Port)
		}
		go serveBoot(nil)
		log.Printf("session stub on %s", addr)
		err = http.ListenAndServe(addr, kevasostub.Handler())
	case "relay":
		if len(os.Args) != 3 {
			err = fmt.Errorf("usage: controller-kevaso relay HOST:PORT")
			break
		}
		err = kevasoexec.Relay(os.Args[2])
	case "definition":
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		err = enc.Encode(kevasodef.KindDefinition())
	default:
		err = fmt.Errorf("unknown command %q (controller, session-stub, relay, definition)", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "controller-kevaso:", err)
		os.Exit(1)
	}
}

func runController() error {
	c, err := client.InCluster("")
	if err != nil {
		if os.Getenv("KVO_CONFIG") == "" {
			return err
		}
		c, err = kevaso.ClientFromConfig(os.Getenv("KVO_CONFIG"), os.Getenv("KVO_CONTEXT"))
		if err != nil {
			return err
		}
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	// The builds InstallDefinition put next to the controller, one per arch; this binary for its own.
	dist := map[string]string{runtime.GOARCH: self}
	for _, arch := range []string{"amd64", "arm64"} {
		p := filepath.Join(kevasodef.DistDir, kevasodef.DistName(arch))
		if _, err := os.Stat(p); err == nil {
			dist[arch] = p
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// SIGHUP: a new build was put in place (InstallDefinition); run it now, in this process,
	// rather than wait for the daemon's restart.
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	go func() {
		<-hup
		log.Printf("controller-kevaso: SIGHUP: running %s again", kevasodef.BinPath)
		err := syscall.Exec(kevasodef.BinPath, os.Args, os.Environ())
		log.Printf("controller-kevaso: re-exec: %v", err)
	}()
	log.Printf("controller-kevaso: watching %s", kevasodef.Resource)
	(&kevasoctl.Controller{C: c, Dist: dist}).Run(ctx)
	return nil
}

// runSession runs the real session service in kevaso mode, configured by the ASK_SHALOM_*
// variables the silo's daemon line exports (internal/kevasoctl/silo.go).
func runSession() error {
	var spec v1.AgentSpec
	if err := json.Unmarshal([]byte(os.Getenv("ASK_SHALOM_AGENT")), &spec); err != nil {
		return fmt.Errorf("ASK_SHALOM_AGENT: %w", err)
	}
	prog, ok := program.Get(spec.Program.Kind)
	if !ok {
		return fmt.Errorf("unknown program %q (have %v)", spec.Program.Kind, program.Kinds())
	}
	sock := os.Getenv("ASK_SHALOM_TMUX_SOCKET")
	if sock == "" {
		sock = "/run/ask-shalom/tmux.sock"
	}
	if err := os.MkdirAll(filepath.Dir(sock), 0o755); err != nil {
		return err
	}
	tm, work := service.Tmux{Socket: sock}, os.Getenv("ASK_SHALOM_WORKDIR")
	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	svc, err := service.New(service.Config{
		Spec: spec, Program: prog, Tmux: tm, OwnServer: true,
		Workdir: work, Panes: service.NewKevasoFromEnv(),
	})
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	service.Prepare(prog, work)
	if err := os.WriteFile("/usr/local/bin/"+program.PaneCommand, program.PaneScript, 0o755); err != nil {
		log.Printf("%s: %v", program.PaneCommand, err)
	}
	go service.KeepLogin(ctx, tm, session.LoginDir, prog.Login())
	ready := make(chan struct{})
	go service.KeepSessions(ctx, tm, prog, spec.Program, work, ready)
	<-ready
	go svc.Run(ctx)
	go func() { <-ctx.Done(); os.Exit(0) }()
	go serveBoot(svc.ServeStatus)
	addr := os.Getenv("ASK_SHALOM_LISTEN")
	if addr == "" {
		addr = fmt.Sprintf("127.0.0.1:%d", session.Port)
	}
	log.Printf("session service: program %s on %s", prog.Kind(), addr)
	return http.ListenAndServe(addr, svc.Handler())
}

// serveBoot answers on the boot port (open to the controller silo only) that this binary runs,
// with its sha256, so the controller knows the push is done and the agent's binary is up. With a
// status handler it also serves session.RouteStatus there, for the controller.
func serveBoot(status http.HandlerFunc) {
	self, err := os.Executable()
	if err != nil {
		log.Printf("boot port: %v", err)
		return
	}
	sum, err := kevasoexec.FileSHA(self)
	if err != nil {
		log.Printf("boot port: %v", err)
		return
	}
	machine := runtime.GOARCH
	if out, err := exec.Command("uname", "-m").Output(); err == nil {
		machine = strings.TrimSpace(string(out))
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(kevasoctl.HeaderBinary, sum)
		if status != nil && r.Method == http.MethodGet && r.URL.Path == session.RouteStatus {
			status(w, r)
			return
		}
		if status != nil && r.Method == http.MethodPost && r.URL.Path == kevasoctl.RouteRestart {
			w.WriteHeader(http.StatusNoContent)
			time.AfterFunc(200*time.Millisecond, func() { os.Exit(0) }) // once it is answered
			return
		}
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusConflict)
			return
		}
		_, _ = w.Write([]byte(machine))
	})
	err = http.ListenAndServe(fmt.Sprintf("0.0.0.0:%d", kevasodef.BootPort), h)
	log.Printf("boot port: %v", err)
}
