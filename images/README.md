# Ask Shalom images

Built locally with Docker from the **repo root** (the Go build needs the whole module). Nothing is
pushed to a registry yet; a target that can't see the local Docker images needs them loaded or pushed.

| Image | Dockerfile | What's in it | Size (arm64) |
|---|---|---|---|
| `ask-shalom/agent-claude:poc` | `images/agent-claude/Dockerfile` | Debian trixie-slim, tmux 3.5a, Claude Code (latest release at build time; 2.1.358 on 2026-12-27), `ask-shalom-session` | 578 MB |
| `ask-shalom/agent-grok:poc` | `images/agent-grok/Dockerfile` | Debian trixie-slim, tmux 3.5a, toolchains, Grok Build (unified `grok`, latest stable at build time; 2.0.25 on 2026-12-28), `ask-shalom-session` | 1.29 GB |
| `ask-shalom/session-service:poc` | `images/session-service/Dockerfile` | Debian trixie-slim, tmux client, `ask-shalom-session` (the Kubernetes sidecar) | 117 MB |

```bash
docker build -f images/agent-claude/Dockerfile -t ask-shalom/agent-claude:poc .
```

```bash
docker build -f images/agent-grok/Dockerfile -t ask-shalom/agent-grok:poc .
```

```bash
docker build -f images/session-service/Dockerfile -t ask-shalom/session-service:poc .
```

Each image records its program's version in `/etc/ask-shalom-program-version`. The CLIs come from
their official installers (`https://claude.ai/install.sh`, `https://x.ai/cli/unified/install.sh`), so a
rebuild takes the newest release. Claude's channel can be picked with
`--build-arg CLAUDE_CHANNEL=stable` (or a version number). Claude's auto-updater is off in the image
(`DISABLE_AUTOUPDATER=1`); a new version means a new image.

## Layout inside the agent images

- User `agent` (uid 1000), home `/home/agent`. **The home is the agent's persistent disk**: the
  program's login (`~/.claude/.credentials.json`, `~/.grok/auth.json`), its sessions and
  the workspace (`~/work`, where sessions start). The CLIs live outside it (`/opt/claude`,
  `/opt/grok`), so mounting a disk on `/home/agent` hides nothing.
- tmux socket: `/run/ask-shalom/tmux.sock` (`ASK_SHALOM_TMUX_SOCKET`).
- Entry point `ask-shalom-session`, default command `serve`.

## How each platform runs them

**Kevaso** (one silo, the agent image alone; the service is the silo daemon):

```
container/vm image: ask-shalom/agent-claude:poc   command: serve
env: ASK_SHALOM_MODE=kevaso  ASK_SHALOM_AGENT=<the Agent's spec as JSON>
```

The service owns the tmux server and pushes one status pane per session to the silo
(`http://169.254.42.1/v1/panes`, or `https://10.66.0.1:15443` when `KEVASO_TOKEN` starts with
`openshell:`). The silo needs `panes: { allow: [status], maxPanes: N }` with N at least the number
of sessions. `ASK_SHALOM_KEVASO_URL` overrides the endpoint. cloud-hypervisor silos boot VM images:
a VM image with the same contents is not built yet.

**Kubernetes** (one pod, two containers, a shared `emptyDir` on `/run/ask-shalom`, as E006):

```
agent:   ask-shalom/agent-claude:poc      args: [keeper]   volume: home PVC on /home/agent
sidecar: ask-shalom/session-service:poc   args: [serve]    env: ASK_SHALOM_MODE=sidecar, ASK_SHALOM_AGENT=...
```

The agent container keeps the tmux server, so sessions run there; the sidecar drives them through
the socket, runs the login check in the agent container (`tmux run-shell`), and serves `/v1/panes`.
Both run as uid 1000.

**Local try-out:** `docker run -d --name t ask-shalom/agent-claude:poc`, then
`docker exec t curl -s localhost:7717/v1/health`. `-e ASK_SHALOM_PROGRAM=standin` swaps in the
stand-in program (a shell loop) to see every state without a signed-in CLI.

## Environment of `ask-shalom-session`

| Variable | Meaning | Default |
|---|---|---|
| `ASK_SHALOM_AGENT` / `ASK_SHALOM_AGENT_FILE` | the Agent spec (`api/v1` AgentSpec) as JSON, inline or in a file | — |
| `ASK_SHALOM_AGENT_NAME` | the agent's own name, told to its program | — |
| `ASK_SHALOM_PROGRAM` | program kind when no spec is given (`claude`, `grok`, `standin`) | set by the agent images |
| `ASK_SHALOM_MODE` | `kevaso`, `sidecar` or `local` | `local` |
| `ASK_SHALOM_LISTEN` | listen address | `127.0.0.1:7717` |
| `ASK_SHALOM_WORKDIR` | where sessions start | `$HOME/work` |
| `ASK_SHALOM_TMUX_SOCKET` | tmux socket | `/run/ask-shalom/tmux.sock` |
| `ASK_SHALOM_KEVASO_URL`, `ASK_SHALOM_KEVASO_INSECURE=1` | Kevaso pane endpoint override, skip TLS check | — |
