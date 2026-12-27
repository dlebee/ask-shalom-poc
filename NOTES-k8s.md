# Kubernetes half: notes for the other sessions

The interfaces in `api/v1`, `target`, `program` and `session` are unchanged. This file lists what the
Kubernetes side expects from the other pieces, and the interface questions it raised.

## What the sidecar (session/service) gets on Kubernetes

The controller runs the sidecar as container `ask-shalom` in every agent pod. Its image and command
are controller flags (`--sidecar-image`, `--sidecar-command` in `deploy/kubernetes/controller.yaml`);
today they point at the stand-in, `controller-k8s sidecar-stub`. To switch to the real sidecar,
change those two flags.

What the sidecar container gets:

| What | Where |
|---|---|
| Listen address | env `ASKSHALOM_LISTEN=127.0.0.1:7717` (localhost only; clients come in by port-forward) |
| Program kind | env `ASKSHALOM_PROGRAM` (`claude`, `cursor`, ...) |
| Agent name | env `ASKSHALOM_AGENT` |
| tmux socket folder | env `ASKSHALOM_TMUX_DIR=/run/tmux`, an `emptyDir` shared with the agent container (E006) |
| Secrets in `spec.secrets` | `/run/secrets/askshalom/<secret name>/<key>`, sidecar only, never the agent (E022) |

The pod runs with `shareProcessNamespace: false` and no service account token.

There is no readiness probe on the sidecar: the kubelet probes the pod IP, and the sidecar listens on
127.0.0.1 only. Suggestion: the sidecar binary gets a `probe` subcommand that GETs
`/v1/health` on localhost and exits 0 or 1. The controller then adds an exec probe.

## What the agent container gets (program/*)

- Image: `program.Get(kind).Image(spec)`. The controller does not override the command, so **the
  image's entrypoint must start the tmux server** on a socket in `/run/tmux` and keep running.
  Proposal: socket `/run/tmux/default`. This is to agree with session 3.
- Working directory and PVC: `/workspace` (the program's login lives there too, so it survives restarts).
- A kind with no registered program gets the placeholder (`alpine:latest` running sleep). When
  `program/claude` and `program/cursor` land, `cmd/controller-k8s/main.go` must blank-import them so
  they register.
- `Validate` errors show up as `phase: Failed` with the message on the Agent.

## Interface questions (owner's call; nothing changed)

1. **`SessionClient` has no `Stop`.** `session.RouteSession` has `DELETE` (stop), but
   `target.SessionClient` cannot call it. Proposal: `Stop(ctx, name string) error`.
2. **Who fills `status.sessions` and `status.login` on Kubernetes?** The sidecar has no API token
   (on purpose). Options: (a) the controller polls each sidecar by port-forward (needs
   `pods/portforward` rights cluster-wide), (b) the sidecar gets a token limited to its own Agent's
   `/status`, (c) leave them empty on Kubernetes and read them live from the sidecar. Today: empty.
3. **Namespaces.** `CreateAgent` needs the namespace to exist already; the target does not create
   namespaces. Should it?
4. **`Placement.Host`** becomes a `kubernetes.io/hostname` node selector, not `spec.nodeName`:
   `nodeName` skips the scheduler, and with it the volume binding of the workspace PVC
   (`WaitForFirstConsumer` storage classes would never bind).

## Layout note

`deploy/kubernetes/manifests.go` is a small Go package, so the target can embed `controller.yaml`
(`go:embed` cannot reach up out of `target/`).
