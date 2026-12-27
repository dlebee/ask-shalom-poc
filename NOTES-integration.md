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

## End to end, timed (2026-12-27, this Mac → personal Kevaso in OVH Vint Hill, and kind)

`./demo.sh chat` (Shalom on `ollama:qwen3.5:4b`) and `./demo.sh mcp` (Claude Code 2.1.355,
`--model haiku`, per-run `--mcp-config` with `--strict-mcp-config`, its own tools off, from an empty
folder). Agent `builder` = claude on personal (placed by Kevaso; the controller is on personal-w1),
`reviewer` = cursor on kind. Each Shalom step is one request, start to reply.

| Step | chat (Qwen) | mcp (Claude Code) |
|---|---|---|
| targets add (kevaso / kubernetes) | 0.63 s / 0.75 s | 0.79 s / 0.05 s |
| targets install (kevaso / kubernetes) | 2.60 s / 0.12 s | 3.02 s / 0.08 s |
| Shalom: create claude agent on personal | 11.45 s (model cold) | 3.21 s |
| Shalom: create cursor agent on kind | 6.71 s | 2.40 s |
| builder Ready (VM boot + Claude Code install + push) | 43.5 s | 46.6 s |
| reviewer Ready (pod, images loaded) | under 1 s after create | under 1 s |
| Shalom: start session (builder / reviewer) | 2.49 s / 2.04 s | 2.78 s / 2.60 s |
| Shalom: send text (builder / reviewer) | 2.78 s / 2.75 s | 3.88 s / 3.13 s |
| Shalom: read back (builder / reviewer) | 3.79 s / 3.60 s | 3.90 s / 4.26 s |
| Shalom: what is going on (all panes) | 2.01 s | 4.18 s |
| Shalom: stop session (builder / reviewer) | 1.98 s / 1.82 s | 3.31 s / 4.18 s |
| Shalom: delete agent (builder / reviewer) | 1.95 s / 1.44 s | 5.41 s / 4.24 s |

Tool time inside those (from `--timing`): Kevaso session calls 80 to 240 ms (an exec relay per
CLI run; about 70 ms on a kept connection), kind 9 to 40 ms, the rest is the model. Qwen's routing
was right on every step. Both agents reported `login: missing` in `Agent.status` and their
sessions `needs-you` with a `sign in:` ask, which is expected: no CLI inside an agent is signed in.

Found on the way and fixed: Cursor's sign-in link screen (after a key on "Press any key to log
in") read as `done`; it is now a `sign in:` ask. In the first MCP run Claude Code, started in the
repository with its own tools on, read "Delete the agent builder" as a code change (its writes were
refused; nothing changed). `demo.sh` now runs it from an empty folder with `--tools ""`, so only
Ask Shalom's tools exist. Worth the same care in any doc that tells people to use Claude Code as
the client.

Not checked: the desktop app's window in `ASKSHALOM_DATA=real` (its backend runs the router in a
test over the demo world, and its config discovery reads the real kvo config and kubeconfig).

## Decisions for the owner

Real design choices the integration ran into; nothing below is in code beyond what the POC needed
to run.

1. **Program image per platform.** `Program.Image(spec)` returns one container image. Kubernetes
   uses it; Kevaso can't (no registry the hosts can pull from), so its controller boots an
   ubuntu-24.04 VM and runs `Install()` at first boot (fetches the CLI every time an agent is
   made). Options: (a) push the agent images to a registry and use openshell-container on Kevaso,
   (b) build a Kevaso VMImage with the program baked in, (c) give `Image` a platform argument.
2. **Who may read `/v1/status`.** On Kubernetes the status listener is on the pod IP, so anything
   in the cluster can read every agent's login state and session names/states (no screen text).
   Options: a NetworkPolicy allowing only namespace `ask-shalom`, a token, or accept it. On Kevaso
   only the controller silo can reach it (`allowFrom`).
3. **Which user runs the program in a Kevaso VM.** Today root (`HOME=/root`): the login sits in
   `/root/.claude`. A dedicated `agent` user (as in the images) needs a `user:` on the daemon and
   the install steps run for that user.
4. **Agent role**: a real field (`spec.description`) or the annotation `askshalom.ai/role` as the
   official place (NOTES-shalom.md #1). Routing quality depends on it.
5. **`SessionBrief.Title`** (and `Ask`): would let `ListAgents` alone feed Shalom's prompt instead
   of one `List` per agent (NOTES-shalom.md #2). The status listener could carry them too.
6. **Cursor and remote control**: keep `cursor-agent` without phone control, add a `grok` program
   for the Grok Build CLI, or the Cursor worker (NOTES-programs.md).
7. **Namespaces**: should `CreateAgent` create a missing namespace? Today it must exist on both
   targets (`demo.sh` creates the kind one).
8. **kvo login contexts**: `target/kevaso` only reads certificate contexts (or `$KVO_TOKEN`). A
   public `api/kvoconfig` in Kevaso would let Ask Shalom use `kvo login` contexts.
9. **Docker on Kevaso hosts**: the `DOCKER-USER` rules above are a host patch. Kevaso's host
   firewall should add them when Docker is present (a Kevaso change, not Ask Shalom's).
10. **Model choice in the desktop app**: real mode offers only `$ASK_SHALOM_MODEL` (default local
    Qwen); the picker doesn't switch models yet. Which models the app should list (Qwen, the
    signed-in Claude CLI, the Cursor CLI) is a product call.
11. **Spec changes after creation** don't reach the workload on Kevaso (delete and create); on
    Kubernetes the pod template is updated. Same behaviour on both, or not?
12. **Status refresh**: controllers poll each Ready agent every 10 s. Fine for a few agents; for
    many, the session service could push (Kevaso panes already do) instead.

## Left running

- kind cluster `ask-shalom-poc`: the controller (namespace `ask-shalom`) on the real images; no
  agents. Namespace `demo` stays.
- personal Kevaso: KindDefinition `agents.askshalom.ai`, silo `ask-shalom/controller` (personal-w1),
  namespace `shalom-demo` with no agents. The earlier `shalom-demo/demo` agent (stub) was deleted.
- The `DOCKER-USER` rules on both personal workers (removal above).
- Ollama (`ollama serve`, qwen3.5:4b) from the shalom session; cleanup in STATUS-shalom.md.
- Local Docker images `ask-shalom/*:poc` and `ask-shalom/controller-k8s:dev` (rebuilt here).
