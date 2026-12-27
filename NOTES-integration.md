# Integration: notes

What the integration pass wired together, what it changed on machines, how long each step takes,
and the decisions left for the owner.

## Changed on the personal workers (Docker forward fix)

Docker on both personal workers (personal-w1 147.135.11.54 = ns100909, personal-w2 147.135.15.26 =
ns100976) has `filter FORWARD policy DROP`, which dropped silo traffic routed between hosts
(NOTES-kevaso.md). On 2026-12-27 two rules were added to `DOCKER-USER` on **each** worker, tagged
with the comment `askshalom-poc`:

```
-A DOCKER-USER -i kvbr0 -o kevaso0 -m comment --comment askshalom-poc -j ACCEPT
-A DOCKER-USER -i kevaso0 -o kvbr0 -m comment --comment askshalom-poc -j ACCEPT
```

`kvbr0` is Kevaso's silo bridge, `kevaso0` its host-to-host tunnel; nothing else is accepted.
`DOCKER-USER` was empty before. The full `iptables-save` from before the change is on each worker in
`/tmp/iptables-before-askshalom.txt` (lost on reboot). The rules are not saved, so a reboot removes
them too. To remove them by hand, on each worker:

```bash
sudo iptables -D DOCKER-USER -i kvbr0 -o kevaso0 -m comment --comment askshalom-poc -j ACCEPT
```

```bash
sudo iptables -D DOCKER-USER -i kevaso0 -o kvbr0 -m comment --comment askshalom-poc -j ACCEPT
```

Check: `sudo iptables -S DOCKER-USER` prints only `-N DOCKER-USER`.

The real fix belongs in Kevaso (its host firewall adds this when Docker is present); see Kevaso gaps
in NOTES-kevaso.md.

## What is wired now

One path, from any client to an agent's tmux session, with no stand-ins:

```
ask-shalom chat (Qwen) ─┐
Claude Code (MCP) ──────┼─ shalom/router ─ shalom/tools ─ target.Target ─┬─ kevaso: exec relay → silo → session service
desktop app ────────────┘    (same tools)                                └─ kubernetes: port-forward → sidecar → agent's tmux
```

- **CLI** (`cmd/ask-shalom`) imports the `kevaso` and `kubernetes` targets. New: `targets install
  NAME` (InstallDefinition), `agents wait AGENT` (until Ready, printing each phase).
- **Desktop app** (`app/`): `assistant.go` is now a thin call into `shalom/router` with the
  `shalom/tools` set (opened through the wiring's Opener, so fake and demo modes use the same
  router). `ASKSHALOM_DATA=real` imports both targets and both programs, takes Shalom's model from
  `shalom/models` (default local Qwen, or `$ASK_SHALOM_MODEL`) and keeps the conversation in
  `~/Library/Application Support/Ask Shalom/memory/`. Voice is still the fake. The app module got
  the same `replace kevaso.com/core/api => …/kevaso/core/api` as the root module (replaces don't carry
  over), and `go mod tidy`.
- **kvo config layout**: the app assumed `contexts:` is a list (kubeconfig). In kvo's file
  (Kevaso `core/internal/kvoconfig`) it is a map of context name → `{server, ca, certificate, key,
  login, namespace}`. `FileDiscoverer.Read` now tells the formats apart by that (map = kevaso, list =
  kubernetes), and `Known()` also reads `$KVO_CONFIG` and `$KUBECONFIG`. `target/kevaso`'s own reader
  already had the map right.
- **Kubernetes**: the controller runs the real images: agent container `ask-shalom/agent-<kind>:poc`
  with `keeper` (owns tmux), sidecar `ask-shalom/session-service:poc` with `serve` in sidecar mode.
  Layout follows images/README.md: home PVC on `/home/agent`, shared `emptyDir` on `/run/ask-shalom`
  (socket `tmux.sock`), uid/gid/fsGroup 1000, env `ASK_SHALOM_*` with the whole AgentSpec as JSON.
  `deploy/kubernetes/kind.sh` builds and `kind load`s all four images. The controller blank-imports
  both programs.
- **Kevaso**: `controller-kevaso session` runs the real session service (session/service, kevaso
  mode: own tmux, panes pushed to the silo) in place of `session-stub`. The binary is still pushed
  over the boot port; the program is installed by the program's `Install()` steps as Kevaso init
  steps in an `ubuntu-24.04` cloud-hypervisor VM, because the POC's agent images are in no registry
  a Kevaso host can pull (an image whose first part has a dot, like `ghcr.io/…`, would still go to
  openshell-container). The daemon runs as root with `HOME=/root`, sessions in `/root/work`.

## Interface changes applied (low risk)

- `target.SessionClient.Stop(ctx, name)` on every implementation (kevaso, kubernetes, fake, the
  app's fake), and a `stop_session` tool (so MCP clients and Shalom can end a session).
- `program.Program.RemoteControl` (was the optional `service.RemoteController`); both real programs
  already had it, the stand-in says "not supported".
- **Status for controllers**: `session.RouteStatus` = `GET /v1/status` → `{program, login,
  sessions: [{name, state}]}` (no titles, no screen text), served on a second listener
  `ASK_SHALOM_STATUS_LISTEN`, `session.StatusPort` 7719. Kubernetes: the sidecar listens on the pod
  IP; the controller reads it every 10 s and fills `status.login` and `status.sessions`; it is also
  the sidecar's readiness probe (the open question in NOTES-k8s.md). Kevaso: the binary answers it
  on the boot port, which only the controller silo may reach (`allowFrom`); same 10 s poll. Both
  share `internal/sessionstatus`.
- Login check runs directly (not through `tmux run-shell`) when the service owns the tmux server:
  tmux 3.4 (Ubuntu 24.04, the Kevaso VM) doesn't print `run-shell` output to the client, so the
  check always said `unknown`. The sidecar still uses `run-shell` (tmux 3.5a in the images).
- `tools.Set.Open` (an Opener; nil = `target.Open`), `shalom/models` (model from a spec string, used
  by the CLI and the app), `AgentRow.Message` (why an agent isn't Ready).
