# Kevaso half: notes

What `target/kevaso`, `cmd/controller-kevaso` and `internal/kevaso*` do, the shortcuts the POC
takes, Kevaso gaps found, and proposed interface changes. Kevaso source was read only.

## How it fits together

- **One binary**, `controller-kevaso`, built for linux by `deploy/kevaso/build.sh`:
  `controller` (the Agent controller), `session-stub` (stand-in session service on
  127.0.0.1:7717), `relay HOST:PORT` (stdin/stdout to a TCP connection, run through exec),
  `definition` (prints the KindDefinition).
- **Definition**: `internal/kevasodef` builds the `KindDefinition` `agents.askshalom.ai` from the
  `api/v1` Go types by reflection (json tags; no `omitempty` = required), plus overrides for what
  types can't say: program kind pattern, enums for phase and session state, CEL rules (claude/cursor
  options must match the kind; a secret+key listed once). Status subresource; columns Program,
  Phase, Host, Workload. Regenerated into `deploy/kevaso/kinddefinition.json`.
- **InstallDefinition** applies the KindDefinition, namespace `ask-shalom`, ServiceAccount, ClusterRole
  and ClusterRoleBinding `askshalom-controller`, and silo `ask-shalom/controller` (cloud-hypervisor,
  ubuntu-24.04, 1 CPU, 1Gi, `serviceAccount`), waits for it to run, and uploads the binary for the
  host's arch (Host `status.arch`) through the silo files API. The daemon waits for the binary and
  runs it. A new binary is renamed into place and the running one is ended; the daemon restarts it.
- **Controller rights** (ClusterRole, nothing else): agents get/list/watch, agents/status update,
  silos get/list/watch/create/delete, silos/exec create, silos/files get/create.
- **Controller**: informers on Agents and Silos (Kevaso's `api/informer`), its own small work
  queue. Per Agent: silo of the same name and namespace, label `askshalom.ai/agent=NAME`, owner
  reference (a record only), placement host → `hostSelector kevaso.com/hostname`, placement
  selector → `hostSelector`. Image: the registered `program.Program`'s `Image()` (built-in name or
  empty → cloud-hypervisor VM; a registry reference → openshell-container), `Install()` → init
  steps. Session service = silo daemon `session`. When the silo runs, the controller uploads its own
  binary into it, waits for the daemon, asks `/v1/health` and `/v1/sessions` through the relay, and
  writes status (Pending / Ready / Failed, host, workload, login, sessions). Agent gone → silos with
  its label deleted; plus a sweep every minute for silos of agents deleted while it was down.
  Agents in `ask-shalom` get `Failed`.
- **Sessions**: `target/kevaso.Sessions` is an `http.Client` whose connections are execs of
  `controller-kevaso relay 127.0.0.1:7717` in the agent's silo; HTTP/1.1 keep-alive reuses the
  stream, so only the first call pays for the exec.

## POC shortcuts

- **Binaries are uploaded, not images.** Kevaso has no registry of its own and the POC has none.
  The product should ship the controller and session service as images (openshell-container) or a
  VMImage. `ASK_SHALOM_KEVASO_BIN` points InstallDefinition at the builds (default
  `deploy/kevaso/bin`).
- **Session service is the stub** (`internal/kevasostub`). When `session/service` exists, the
  silo daemon line in `internal/kevasoctl/silo.go` changes to run it; the binary must be in the
  silo the same way (or in the program image). The relay stays.
- **Programs**: the controller uses `program.Get(kind)` if a program is registered; none is
  imported yet. Once `program/claude` and `program/cursor` exist, add blank imports in
  `cmd/controller-kevaso/main.go`. Without one, the silo is plain ubuntu-24.04.
- **Spec changes after creation** don't update the silo (delete and create again).
- **Env**: Kevaso silo `env` only takes values from secrets, so agent settings
  (`ASKSHALOM_AGENT`, `ASKSHALOM_PROGRAM`, `ASKSHALOM_PROGRAM_SPEC`, `ASKSHALOM_SESSION_ADDR`,
  `ASKSHALOM_REMOTE_CONTROL`) are exported on the daemon's command line.
- **Secrets**: `use: api-key:HOST` with a key → Kevaso `proxy` delivery to HOST; anything else →
  `file` under /run/secrets. Not exercised yet.
- **Sizes**: agent silos 2 CPU, 4Gi, 20Gi disk (workspace.size overrides the disk). Not in the spec.

## Kevaso gaps (for the Kevaso backlog, not fixed here)

- **kvo login contexts** can't be used by another Go program: the token store and refresh live in
  `core/internal/kvoconfig` and `core/internal/login`. `target/kevaso` reads certificate contexts
  itself and takes `$KVO_TOKEN` for login contexts. A public `api/kvoconfig` would fix it.
- **No cascade on owner references** (E013): the controller and `DeleteAgent` delete silos themselves.
- **No port-forward**: reaching a port in a silo needs an exec of a relay program inside it.
- **`sdk/controller` pulls gRPC** (the sdk module's go.mod), so a dependency-light controller can't
  use it; the POC copies its queue idea (~100 lines).
- **Silo env from literal values** isn't supported (secrets only).

## Proposed interface changes (not made)

- `target.Target`: none needed so far.
