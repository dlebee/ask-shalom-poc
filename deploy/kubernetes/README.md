# Ask Shalom on Kubernetes

| File | What |
|---|---|
| `crd.yaml` | The Agent CRD, generated from `api/v1` (`go run ./internal/k8scrd/gen > deploy/kubernetes/crd.yaml`) |
| `controller.yaml` | Namespace `ask-shalom`, RBAC, the controller Deployment |
| `Dockerfile`, `kind.sh` | Controller image (also the stand-in sidecar), loaded into a kind cluster |
| `agent-example.yaml` | An Agent to try |

## Try it on kind

Build the image and load it into the cluster:

```bash
./deploy/kubernetes/kind.sh ask-shalom-poc
```

Install the CRD and the controller:

```bash
kubectl apply -f deploy/kubernetes/crd.yaml -f deploy/kubernetes/controller.yaml
```

Create an agent:

```bash
kubectl create namespace demo
```

```bash
kubectl apply -f deploy/kubernetes/agent-example.yaml
```

```bash
kubectl get agents -A
```

Each Agent gets a StatefulSet of the same name: pod `<name>-0` with containers `agent` and
`ask-shalom` (the sidecar), and PVC `workspace-<name>-0`. Deleting the Agent deletes all of them.

The whole path through `target/kubernetes` (install, health, hosts, create, wait for Ready,
sessions over port-forward, delete):

```bash
go run ./internal/k8sdemo
```

kubectl must be within one minor version of the cluster. kind v0.33 runs Kubernetes 1.37.
