// Command gen writes the Agent CRD as YAML: go run ./internal/k8scrd/gen > deploy/kubernetes/crd.yaml
package main

import (
	"fmt"
	"os"

	"sigs.k8s.io/yaml"

	"github.com/dlebee/ask-shalom-poc/internal/k8scrd"
)

func main() {
	out, err := yaml.Marshal(k8scrd.CRD())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print("# Generated from api/v1 by internal/k8scrd/gen. Do not edit.\n" + string(out))
}
