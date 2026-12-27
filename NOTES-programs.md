# Notes from the programs + session service session (poc/programs)

Interface changes and things the other sessions need to know. Nothing in `program/`, `session/` or
`api/v1` was changed.

## Additions (no change to the shared interfaces)

1. **`service.RemoteController`** (in `session/service`, optional for a `program.Program`):
   `RemoteControl(spec, name, cmd) (newCmd []string, keys string, err error)`. `RemoteControl` is
   on `AgentSpec`, not `ProgramSpec`, so `SessionCommand` can't see it; the service asks the program
   separately when `spec.remoteControl` is set. Suggest moving it into `program.Program` when the
   interfaces are next touched.
2. **`Answer()` returns tmux key names, space separated** (`"Enter"`, `"Escape"`, `"y"`,
   `"y Enter"`). The contract didn't say literal text or key names.
3. **Login "expired"**: `LoginCheck` only reads files/env (it never runs a command that might talk
   to the server or refresh a token), so its exit code can say `valid` or `missing`. The service
   reports `expired` when the check says valid but a session's screen asks for a sign-in. Programs
   mark those asks with the prefix `sign in:` (`service.LoginAsk`).
4. **How the service gets its Agent**: env `ASK_SHALOM_AGENT` (spec JSON) or
   `ASK_SHALOM_AGENT_FILE`, and `ASK_SHALOM_MODE=kevaso|sidecar|local`. Controllers should set
   these (see `images/README.md`). Mode isn't auto-detected: cloud-hypervisor silos have no
   `KEVASO_TOKEN` to detect it by.
5. **`done` is decided partly by the service**: a program returns `idle` when its prompt is back;
   the service turns that into `done` when a turn was asked for (prompt, send, answer) and the
   session was seen working or 3 s passed. A program may also return `done` itself (Claude does,
   from its ⏺ marker). A dead tmux pane is `done` (exit 0) or `failed` (with the last line printed).
6. **Answer is refused (500) unless the session is `needs-you`**, so a stale client can't press Enter
   into a running session.
7. A **stand-in program** (`standin`, in `session/service/standin`) is registered in the binary
   for trying the service without a signed-in CLI.

## Questions for the owner

- **Cursor and Remote Control.** The Cursor CLI the official installer gives today
  (`cursor-agent` 2026.12.23-045d656) has no `/remote`. Remote Control (`/remote`) belongs to xAI's
  **Grok Build CLI** (`grok` 2.0+, docs.grok.com/build/features/remote-control), a separate program.
  The cursor program reports "remote control: not supported" instead of typing an unknown command.
  Options: (a) keep `cursor-agent` and accept no phone control for it, (b) add a third program kind
  `grok` for the Grok Build CLI, (c) use the Cursor My Machines worker (E021 test B). Not decided
  here.
- **`claude auth status`** exits 1 when logged out and prints `loginExpiresAt`, but whether it
  refreshes the token wasn't checked (needs a signed-in agent, E015), so it isn't the login check.

## Verified vs not

Verified in Docker on 2026-12-27 (arm64, unsigned CLIs): every route, tmux start/send/output/answer/
stop, `idle → running → done`, `needs-you → approve → done`, `failed` with exit status, panes, the
sidecar layout (keeper in the agent container, service in another container on the shared socket),
login `missing`/`valid`/`expired`, Kevaso push batching (unit test with a mock endpoint).

Read from the real CLIs but **not seen with a signed-in CLI**: Claude Code's working marker
(`esc to interrupt`), its permission prompts (`Do you want to …` + `1. Yes`), its ⏺ answer
marker and `API Error`; Cursor's `ctrl+c to stop` / `Generating`, its approval menu
(`Run (once) (y)`, `Skip (esc or n)`) — taken from the cursor-agent bundle. Seen for real: both
CLIs' first-run and sign-in screens. A run with the owner signed in inside an agent (E015) should
confirm these markers.

Not done: a Kevaso silo run (pushes to a real silo), a VM image for cloud-hypervisor silos,
`claude --remote-control` in a signed-in agent (E020), resuming sessions after an agent restart.
