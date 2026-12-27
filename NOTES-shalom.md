# Shalom + MCP server: notes (branch poc/shalom)

## What is here

| Path | What |
|---|---|
| `config/` | The client's only stored state: `targets.json` (name, platform, config, context) under the user config dir (`~/Library/Application Support/ask-shalom/` on macOS). `ASK_SHALOM_CONFIG` overrides the path. |
| `target/fake/` | In-memory `target.Target`, platform `fake`. Three agents (builder, docs in `team`; infra in `ops`), sessions, one `needs-you`. Optional state file in `Ref.Config` so separate CLI runs share state. `fake.Latency` simulates a slow platform; `fake.Forget(name)` resets. |
| `shalom/tools/` | The one tool set. The MCP server serves it, Shalom's router calls the same functions in process. Resolves agents across all targets (`name`, `ns/name`, `target/ns/name`), caches the agent list 5 s and session clients per agent. |
| `mcp/` | MCP server, official Go SDK v1.9.1, stdio and streamable HTTP (`/mcp`, localhost, no auth). Tool errors are returned as tool results (`isError`), so the client model can correct itself. |
| `shalom/router/` | Shalom: dispatcher prompt, model picks a tool, router runs it, relays. Action tools (send, start, answer, show, create, delete) are relayed straight back with no second model call. Live agent list goes after the conversation so the prefix stays cacheable. |
| `shalom/ollama/` | Local model, default `qwen3.5:4b`, `think:false`, `temperature 0`, kept warm 30 m. |
| `shalom/cli/` | No-API-key models: `claude -p` (tools off, no MCP, no session saved) and `cursor-agent -p --mode ask` in an empty folder. Tool calls are emulated: the model answers one JSON object. |
| `shalom/memory/` | Per-device JSON-lines file (`memory/<hostname>.jsonl` next to targets.json). Keeps only user words and Shalom's replies, never tool traffic or agent output. Over 24 messages: older ones fold into one clipped summary note (no model call). |
| `cmd/ask-shalom/` | `targets add/list/remove`, `agents list/sessions/create/delete`, `tool NAME JSON`, `chat`, `bench`, `mcp [--http ADDR]`. Platforms are blank-imported in `platforms.go`. |

## Interface changes / proposals (not made; the contract files are untouched)

1. **Agent role.** Shalom picks agents by what they are for. I read it from the annotation `askshalom.ai/role` (`tools.RoleAnnotation`). Proposal: make it a field, `spec.description` (or `metadata.annotations["askshalom.ai/role"]` as the official spot). Without it, routing falls back to agent names only.
2. **`v1.SessionBrief` has no title.** The router puts session titles in the prompt (they help a lot: "parser tests failing" → the session titled "Parser work"). Today that costs one session-service `List` per agent (cached 5 s). Proposal: add `Title` (and `Ask` for needs-you) to `SessionBrief`, so `ListAgents` alone is enough.
3. **`Capabilities.ToolCalls`** is true for the CLI models, though their tool calls are emulated in JSON. If anything needs to know, add `NativeTools bool`.
4. **`shalom.Memory`**: my implementation adds `Clear()`; consider it for the interface (a "forget this conversation" button).
5. **`target.SessionClient` has no `Stop`** though the session service has `DELETE /v1/sessions/{name}`. No tool needs it yet; a `stop_session` tool would.
6. **`show_pane`**: the tool set has an `OnShow` callback (target, agent, pane) that a UI sets; the CLI prints the pane. The desktop app should hook it.
7. **Merging the real targets**: add to `cmd/ask-shalom/platforms.go`
   `_ "github.com/dlebee/ask-shalom-poc/target/kevaso"` and `_ ".../target/kubernetes"`. Nothing else in this branch names a platform.

## Measurements (this Mac, Apple M3 Pro, 2026-12-27)

Bench: `ask-shalom bench` — 14 requests (named, implied, status, answer yes/no, start session, two ambiguous), fresh fake target per case, after one warm-up. Routing = request to the model's first decision. Total = until the reply.

| Model | Correct | Routing median | Routing p90 | Total median | Total p90 |
|---|---|---|---|---|---|
| `ollama:qwen3.5:4b` (2 runs) | 28/28 | 1.60 s | 1.86 s | 1.69 s | 1.88 s |
| `claude:haiku` (Claude CLI 2.1.355, `claude -p`) | 14/14 | 1.55 s | 1.92 s | 1.76 s | 2.93 s |
| `cursor:grok-4.7-low-fast` (Cursor CLI 2026.12.23) | 14/14 | 6.18 s | 8.32 s | 6.36 s | 10.63 s |

First qwen run scored 10/14: the model built `builder/team/bench-1` from the prompt's "(target, ns)" text, and picked a running session over the idle `main`. Fixed by listing a plain agent id, adding session titles, and a resolver that accepts mixed-up parts.

Tool calls themselves on the fake target: under 1 ms. MCP stdio connect + initialize with the Go SDK client: 9 ms.

Real MCP clients against the fake target:
- Go SDK client over stdio: `go test ./mcp` builds the binary, lists the 12 tools, lists agents, sends to builder/main, reads it back, gets a tool error for an unknown agent.
- Claude Code 2.1.355 with a per-run `--mcp-config` file and `--strict-mcp-config` (global config not touched): listed agents, sent to builder/main, read the output — 3 tool calls, 4.9 s. Plain "Ask the docs agent to write a changelog for v2." with haiku: list_agents then send_to_session, 2.5 s.
- Streamable HTTP: `initialize` over curl answers with the server's instructions.

## Try it

```bash
go build -o ask-shalom ./cmd/ask-shalom
./ask-shalom targets add demo --platform fake
./ask-shalom agents list
./ask-shalom chat --timing
./ask-shalom chat --model claude:haiku --timing
./ask-shalom bench
```

Claude Code as Shalom, one run only:

```json
{"mcpServers":{"ask-shalom":{"type":"stdio","command":"/abs/path/ask-shalom","args":["mcp","--log","/tmp/ask-shalom-mcp.log"]}}}
```

```bash
claude --mcp-config mcp.json --strict-mcp-config --allowedTools mcp__ask-shalom
```

## Next

- A shortcut before the model: requests that start with a known agent name could go straight to `send_to_session` (E023 step 5 measures it).
- Stream the model's reply for voice (Ollama `stream:true`), so speech starts before the reply ends.
- Wire to the real targets once `target/kevaso` and `target/kubernetes` land; the fake latency knob shows what slow platforms do to routing (the agent list is fetched before the model call).
