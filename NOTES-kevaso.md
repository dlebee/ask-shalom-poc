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
  ubuntu-24.04, 1 CPU, 1Gi, `serviceAccount`), waits for it to run, and uploads through the silo
  files API (as the user) every linux build into `/opt/ask-shalom/dist/` and the one for its host's
  arch (Host `status.arch`) as the controller's own binary. The daemon waits for the binary and
  runs it. A changed build is renamed into place and the controller gets SIGHUP: it re-executes
  itself in about 1 s (a kill would wait for Kevaso's daemon restart, about 30 to 55 s).
- **Controller rights** (ClusterRole, nothing else): agents get/list/watch, agents/status update,
  silos get/list/watch/create/delete. No exec, no files, no secrets, no hosts.
- **Controller**: informers on Agents and Silos (Kevaso's `api/informer`), its own small work
  queue. Per Agent: silo of the same name and namespace, label `askshalom.ai/agent=NAME`, owner
  reference (a record only), placement host → `hostSelector kevaso.com/hostname`, placement
  selector → `hostSelector`. Image: the registered `program.Program`'s `Image()` (built-in name or
  empty → cloud-hypervisor VM; a registry reference → openshell-container), `Install()` → init
  steps. Session service = silo daemon `session`.
- **Binary delivery (push)**: a program in a silo can't exec into another silo (Kevaso gap below),
  so each agent silo declares port `askshalom-boot` 7719 in a service whose only `allowFrom` is
  `ask-shalom/controller`. The `session` daemon script checks `/opt/ask-shalom/controller-kevaso`
  against the sha256 for its machine pinned in the silo spec; if it's missing, a one-shot python3
  receiver on 7719 answers `GET /arch` with `uname -m` and takes `PUT /bin` only with that sha256,
  then the script execs the binary. The running binary keeps answering on 7719 with header
  `Askshalom-Binary: SHA256`, which is how the controller knows it's up.
- **Status**: Pending (silo phase, "session service starting"), Ready (silo Running, daemon
  Running, binary answering on the boot port), Failed (silo Failed, name taken, or the agent is in
  `ask-shalom`). Host and workload are set. Login and sessions stay empty: the session service
  listens on the agent's localhost only, which the controller can't reach (proposal below).
- **Delete**: Agent gone → the controller deletes silos with its label (seen: about 1 s after
  `kvo delete agent`); a sweep every minute catches deletes it missed while down.
  `DeleteAgent` in the target also deletes the silo itself.
- **Sessions**: `target/kevaso.Sessions` is an `http.Client` whose connections are execs of
  `controller-kevaso relay 127.0.0.1:7717` in the agent's silo; HTTP/1.1 keep-alive reuses the
  stream, so only the first call pays for the exec.

## POC shortcuts

- **Binaries are uploaded, not images.** Kevaso has no registry of its own and the POC has none.
  The product should ship the controller and session service as images (openshell-container) or a
  VMImage. `ASK_SHALOM_KEVASO_BIN` points InstallDefinition at the builds (default
  `deploy/kevaso/bin`).
- **Session service is the stub** (`internal/kevasostub`). When `session/service` exists, the
  daemon line in `internal/kevasoctl/silo.go` runs it instead of `session-stub`; it must be in the
  silo the same way (built into controller-kevaso, pushed alongside it, or in the program image).
  The relay and the boot-port answer stay in controller-kevaso.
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

## Results on the personal cluster (2026-12-27, Kevaso v0.1.0-rc.27.dynmem.1)

- InstallDefinition: about 9 s when the controller silo exists; a first install waits for the
  silo (about 20 s).
- Agent create → Ready: 37 to 55 s with agent and controller on the same host (silo boot about
  20 s, then push and start).
- Sessions through `target/kevaso`: first call about 320 ms (opens the exec), then about 70 ms per
  call on the kept connection (Mac → OVH Vint Hill).
- Delete: silo gone at once through `DeleteAgent`, about 1 s through the controller.
- The KindDefinition refused: claude options with kind cursor, kind `Claude`, an unknown spec
  field, the same secret twice, a missing program.
- **Agents on another host than the controller don't become Ready on personal** (below).

## Environment problem on personal: Docker drops silo traffic between hosts

Both personal workers run Docker (for OpenShell). Docker's iptables-nft `filter FORWARD` chain has
`policy DROP`. Kevaso's own nftables forward chain accepts the packet, but every base chain on the
hook must accept, so traffic routed from a silo on one host to a silo on another is dropped. Seen:
w2's Kevaso rule `ip saddr 10.64.2.2 ip daddr 10.64.3.2 tcp dport 7719 accept` was in place, and
`iptables -L FORWARD` showed the DROP counter rising on both workers (516 and 110 packets). Traffic
between silos on the same host is bridged and works. This breaks every cross-host `allowFrom`
(and likely HostPort and LoadBalancer paths into silos) on hosts with Docker, not just Ask Shalom.
Fix on the hosts (not done; the hosts are not this session's to change): accept Kevaso's
interfaces in `DOCKER-USER`, e.g. `iptables -I DOCKER-USER -i kevaso0 -o kvbr0 -j ACCEPT` and
`-i kvbr0 -o kevaso0`, or have Kevaso's host firewall add that when Docker is present.

## Kevaso gaps (for the Kevaso backlog, not fixed here)

- **No exec or files from inside a silo.** `client.InCluster` adds `Kevaso-Local: 1` with a
  wrapping transport, and `upgradeClient` drops it (it reuses only a plain `*http.Transport`), so
  every stream is refused with "every request needs the header Kevaso-Local: 1". Even with the
  header, the host endpoint (`internal/agent/endpoint.go` `serveAPI`) forwards plain requests only,
  no upgrades. And silos can't reach the API server's own address. So an in-cluster controller can't
  exec into or copy files into silos it manages.
- **Docker's FORWARD policy drop** on hosts with OpenShell (above).
- **Secrets hold at most 64 KiB**, so they can't carry a binary.

- **kvo login contexts** can't be used by another Go program: the token store and refresh live in
  `core/internal/kvoconfig` and `core/internal/login`. `target/kevaso` reads certificate contexts
  itself and takes `$KVO_TOKEN` for login contexts. A public `api/kvoconfig` would fix it.
- **No cascade on owner references** (E013): the controller and `DeleteAgent` delete silos themselves.
- **No port-forward**: reaching a port in a silo needs an exec of a relay program inside it.
- **`sdk/controller` pulls gRPC** (the sdk module's go.mod), so a dependency-light controller can't
  use it; the POC copies its queue idea (~100 lines).
- **Silo env from literal values** isn't supported (secrets only).

## Proposed interface changes (not made)

- `target.Target`: none needed.
- `session`: to fill `Agent.status.login` and `status.sessions` on Kevaso, either the session
  service also answers `GET /v1/health` and `GET /v1/sessions` on a second listener that the
  platform restricts to the controller (Kevaso: the agent's silo IP, `allowFrom` the controller),
  or it pushes a status pane (E008) that the controller reads with the panes API. The first is
  one line in the session service; say which and the controller side is small.
