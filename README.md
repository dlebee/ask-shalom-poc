# Ask Shalom POC

A proof of concept, not the product. Clean parts get lifted into the real build later; the rest is
thrown away. Built on the interfaces the real one will keep.

## Rules

- **Interfaces first.** `target.Target` (platforms), `program.Program` (agent programs),
  `session` (the in-agent session service), `shalom.Model` and `shalom.Voice`. Nothing outside an
  implementation may assume Kevaso, Kubernetes, Claude or Cursor.
- **One resource, two platforms.** `askshalom.ai/v1`, `kind: Agent`, generated from `api/v1` as a
  Kevaso KindDefinition and a Kubernetes CRD. `spec.program.kind` is `claude` or `cursor`, each with
  its own options; the rest of the spec is shared.
- **Controllers live in the `ask-shalom` namespace** on each target. Agents go in any other namespace.
- **No API keys on the user's machine.** Shalom's model uses what is already signed in locally (the
  Claude CLI, the Cursor CLI) or a local model. POC: local Qwen through Ollama first.
- **Agent programs: Claude Code and Cursor (Grok Build).** Both required.
- **Sessions live in the agent** (tmux, behind the session service on localhost). Shalom keeps only
  its own light conversation, per device, and never a copy of an agent's sessions.
- **Fast.** Shalom talks to each agent's session service directly through the target; no central hub
  in the path. Measure response times.
- **Light on tests** until the POC is stable.

## Layout

```
api/v1/      Agent types (source of the KindDefinition and the CRD)
target/      Target interface + registry           kevaso/, kubernetes/ implementations
program/     Program interface + registry          claude/, cursor/ implementations
session/     session service contract              service/ (in-agent daemon / sidecar)
shalom/      Model, Voice, Memory interfaces       ollama/, router, MCP server, web UI
cmd/         ask-shalom (client: CLI, MCP, UI), controller-kevaso, controller-k8s, sidecar
```
