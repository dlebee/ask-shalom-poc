// controller-kevaso is Ask Shalom's one binary on Kevaso:
//
//	controller-kevaso controller     the Agent controller (in a silo in namespace ask-shalom)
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
	"os/signal"
	"syscall"

	"kevaso.com/core/api/client"

	"github.com/dlebee/ask-shalom-poc/internal/kevasoctl"
	"github.com/dlebee/ask-shalom-poc/internal/kevasodef"
	"github.com/dlebee/ask-shalom-poc/internal/kevasoexec"
	"github.com/dlebee/ask-shalom-poc/internal/kevasostub"
	"github.com/dlebee/ask-shalom-poc/session"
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
	case "session-stub":
		addr := os.Getenv("ASKSHALOM_SESSION_ADDR")
		if addr == "" {
			addr = fmt.Sprintf("127.0.0.1:%d", session.Port)
		}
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
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Printf("controller-kevaso: watching %s", kevasodef.Resource)
	(&kevasoctl.Controller{C: c, Binary: self}).Run(ctx)
	return nil
}
