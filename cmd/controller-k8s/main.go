// Command controller-k8s is the Ask Shalom controller for Kubernetes: for each Agent, a StatefulSet
// with the agent and its sidecar. It runs in the ask-shalom namespace (deploy/kubernetes).
//
//	controller-k8s                run the controller
//	controller-k8s sidecar-stub   serve the session routes in memory (stand-in sidecar)
package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/selection"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/internal/k8sapi"
	"github.com/dlebee/ask-shalom-poc/internal/k8scontroller"
	"github.com/dlebee/ask-shalom-poc/internal/k8sstub"
	_ "github.com/dlebee/ask-shalom-poc/program/claude"
	_ "github.com/dlebee/ask-shalom-poc/program/cursor"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "sidecar-stub" {
		sidecarStub()
		return
	}

	var img k8scontroller.Images
	var sidecarCommand string
	flag.StringVar(&img.Placeholder, "placeholder-image", "alpine:latest", "agent image when no program is registered for the agent's kind")
	flag.StringVar(&img.Sidecar, "sidecar-image", "", "Ask Shalom sidecar image")
	flag.StringVar(&sidecarCommand, "sidecar-command", "", "sidecar command, space separated (empty: the image's entrypoint)")
	flag.Parse()
	if sidecarCommand != "" {
		img.SidecarCommand = strings.Fields(sidecarCommand)
	}
	ctrl.SetLogger(zap.New())

	if err := run(img); err != nil {
		ctrl.Log.Error(err, "controller stopped")
		os.Exit(1)
	}
}

func run(img k8scontroller.Images) error {
	if img.Sidecar == "" {
		return fmt.Errorf("--sidecar-image is required")
	}
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{corev1.AddToScheme, appsv1.AddToScheme, k8sapi.AddToScheme} {
		if err := add(scheme); err != nil {
			return err
		}
	}

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsserver.Options{BindAddress: "0"},
		HealthProbeBindAddress: ":8081",
		// Only agent pods: the controller has no business caching every pod in the cluster.
		Cache: cache.Options{ByObject: map[client.Object]cache.ByObject{
			&corev1.Pod{}: {Label: agentPods()},
		}},
	})
	if err != nil {
		return err
	}
	if err := (&k8scontroller.Reconciler{Client: mgr.GetClient(), Images: img}).SetupWithManager(mgr); err != nil {
		return err
	}
	if err := mgr.AddHealthzCheck("ping", healthz.Ping); err != nil {
		return err
	}
	if err := mgr.AddReadyzCheck("ping", healthz.Ping); err != nil {
		return err
	}
	return mgr.Start(ctrl.SetupSignalHandler())
}

// sidecarStub serves the session routes on ASKSHALOM_LISTEN until the real sidecar exists.
func sidecarStub() {
	addr := os.Getenv("ASKSHALOM_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:7717"
	}
	fmt.Println("sidecar stub listening on", addr)
	if err := http.ListenAndServe(addr, k8sstub.Handler(os.Getenv("ASKSHALOM_PROGRAM"))); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// agentPods selects the pods that carry the agent label, whatever its value.
func agentPods() labels.Selector {
	has, err := labels.NewRequirement(v1.LabelAgent, selection.Exists, nil)
	if err != nil {
		panic(err)
	}
	return labels.NewSelector().Add(*has)
}
