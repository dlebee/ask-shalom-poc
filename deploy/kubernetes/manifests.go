// Package kubernetes holds the controller install for target/kubernetes to apply. The CRD next to it
// (crd.yaml) is generated for kubectl users; the target builds it from api/v1 directly.
package kubernetes

import _ "embed"

//go:embed controller.yaml
var Controller []byte

// ControllerImage is the image controller.yaml runs; kind.sh builds and loads it.
const ControllerImage = "ask-shalom/controller-k8s:dev"
