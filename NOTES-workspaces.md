# Workspaces

The same shape everywhere: **where → workspace → session**.

- **Where** is an agent on Kevaso or Kubernetes, or a computer (this Mac first, others over SSH later).
- A **workspace** is a folder there, usually a project. Sessions in one workspace share its files.
- A **session** is one conversation with a program (Claude Code, Grok Build) in a workspace.

The types are in `session/api.go`: `Workspace`, `WorkspaceRequest`, `Session.Workspace`,
`StartRequest.Workspace`, `RouteWorkspaces`. `target.SessionClient` gets two methods:

    Workspaces(ctx context.Context) ([]session.Workspace, error)
    AddWorkspace(ctx context.Context, req session.WorkspaceRequest) (session.Workspace, error)

Session names stay unique within their place, so every address (`agent`, `session`) works as before; a
workspace narrows a search, it is not part of the address. An older agent's sessions have none and show
under `home`.

A computer is a target of platform `local`, with one agent: the computer itself. It can't be created,
resized, deleted or signed in to, and nothing is installed. `Session.Name` is the title its program shows.

## This Mac

`target/local` is a target of platform `local`. Its one agent, `this-mac` in namespace `local`, is the computer
itself, and its sessions are the owner's own Claude sessions. Settings, Targets adds it without a config file.

- **List:** `claude agents --json`, Claude's own command, about 0.1 s. A workspace is the git project a session's
  folder is in (the main one for a worktree), else the folder. `home` is the home folder. Left out are
  sessions in temporary folders and Ask Shalom's own helpers. Closed chats aren't listed.
- **Names:** two sessions with one name both get the first four characters of their id. A name from before a
  rename still finds its session.
- **Reading:** the end (8 MB, 400 messages) of the file Claude keeps, `~/.claude/projects/*/<id>.jsonl`. That
  format isn't documented, so a Claude update can break it.
- **Privacy:** the overview reads no conversation, and the news in Shalom's chat skips what the owner does in
  Claude itself (`AgentView.Computer`). Shalom's model does get the names of sessions and folders.
- **Sending:** through the Ask Shalom mod (`claude-ask-shalom-extension`), as files in
  `~/.shalom/claude/<id>.in/`. A session without it says "Can't receive messages yet". Words a session doesn't
  take within 20 s of being idle are taken back. Nothing is sent while it asks the owner something.
- **Not from here:** starting, stopping, approving, changing the model, opening files.

Checked for real: the list on the owner's Mac (names, folders, states only), also with the short PATH of an app opened from
Finder; sending to a throwaway `claude -p` session with the mod, idle (answer in 1.4 s) and while at work. In the
app, with a stand-in `claude`: Settings, the overview, reading, sending, and the message without the mod.
`LOCAL_LIST=1` and `LOCAL_SEND=<mod folder>` run the first two again (`go test ./target/local/claude -v`).

Not checked: sending into a session inside Claude Desktop; the state `waiting` (assumed from the mod's own
code, never seen in the list); Shalom routing by voice to these sessions; the menu's workspace level, which is in the other
branch. Until the first words arrive, "Working…" counts from the session's previous message.

**Passing messages on:** not every session has to load the mod. One session that has it can pass messages on to the
others through Claude Desktop, without the microphone (mod commit 7a019b1, local only). The owner types `/shalom relay` in that
session, and `/shalom relay off` to stop; it is also off after a restart. It covers sessions with a live process used in
the last 3 days, 20 at most, and opens no conversation. `target/local` finds them by `sessionPid` in the
`local_….json` files. A message the mod refuses isn't tried again: the session shows as failed, with the mod's reason.
One that was taken but never shows up in the session counts as failed after 20 s.

Checked with `TestRelayForReal` (`LOCAL_SEND=<mod folder>`): two throwaway Claude sessions, one of them passing on, with a
stand-in for Claude Desktop's own tools between them. Not checked: Claude Desktop's real tools called from the mod, and the exact
words it puts around such a message. If those differ, the answer isn't recognized and the message shows as failed.
The mod isn't ready to install for others.

### Another computer, over SSH (design only)

- Same target, platform `local`, with `Ref.Context` naming a host of the owner's `~/.ssh/config`; its agent has that name.
- `claude.run` becomes `ssh HOST claude agents --json`; git folders, the end of a conversation and the mod's box are read and
  written over the same connection, kept open with `ControlMaster`. They are the places in this
  package that touch files, so they move behind one small interface (run, read the end of a file, put a file).
- It uses the owner's SSH keys and agent, never a password, and `BatchMode=yes`, so it fails instead of asking.
- The other computer needs Claude Code and, to receive, the mod. A Mac that sleeps shows as unreachable.

## Who builds what (Dec 29)

| | Remote agents | This Mac |
|---|---|---|
| Branch, folder | `workspaces`, `../ask-shalom-poc-wt/workspaces` | `this-mac`, `../ask-shalom-poc-wt/this-mac` |
| Owns | `session/service`, `internal/*ctl`, `target/kevaso`, `target/kubernetes`, `target/fake`, `target.SessionClient`, `shalom/*`, `mcp`, the menu, chat and session screens | `target/local` (new), its registration, Settings (Targets), what the app hides for a computer |

## Remote agents: how it works

- `home` is the agent's work folder. The other workspaces are the git repos directly in it (whoever cloned
  them), the repos of its spec (also deeper down), and what was added through the service. What was added is
  noted in `~/.config/ask-shalom/workspaces/NAME` on the agent's disk.
- `session/service/workspaces.sh` does the work where the program runs, because the Kubernetes sidecar
  doesn't have the disk. A clone runs on its own into a hidden folder; `Workspace.State` is `cloning` or
  `failed` (with `Message`), and "" when ready. A failed one is shown for an hour, and its name can be used
  again. A start in a workspace that is being cloned waits up to 20 s.
- A session's workspace and folder are tmux options, and in the sessions file, so it comes back there.
- Claude Code asks "Trust this folder?" for each repo, also inside a trusted folder. The service says yes
  before the first session in a workspace (`program.Truster`).
- An older session service has only `home`. Adding, or starting in another, says that Ask Shalom has to be
  installed again on the target. On Kubernetes the agent images change too: they keep the sessions file.
- Shalom: `add_workspace`, and `workspace` on `start_session`, whose agent can be left out when only one has
  that workspace. System prompt and tools: 13,479 characters before, 14,406 after (`TestPromptSize`).
- App: `AgentView.Workspaces` is asked for every 15 s, or at each refresh during a clone.

## Checked (Dec 29)

- Go tests, the app's with `-race`; the service's also in a Linux container with tmux, as on Kevaso and as
  on Kubernetes; `tsc`; the demo in a browser. Routing with Haiku: 20 of 20, and 9 of 9 for workspaces.
- kind and the personal Kevaso cluster, with throwaway agents, deleted since: a repo, an empty folder, a repo
  that isn't there, a big repo in the background, a nested repo of the spec, sessions in each, Claude Code
  opening in the repo without asking for trust, sessions back in their folders after a restart, and an agent
  with the older service.
- On Kevaso the new service ran in a silo made with `SiloFor`, not through `InstallDefinition`: that would
  have restarted the service of the owner's agent there.

## Not checked

- Updating existing agents through `InstallDefinition`, on either platform.
- A signed-in Claude resuming a conversation in a workspace after a restart, and Grok in a workspace.
- The local Qwen model with the new prompt and tools.

## Both together (Dec 29)

Merged to main. Checked: all Go tests, `tsc`, and the demo with a made-up Mac next to two agents. The tabs of
the live pane leave out the computer's sessions until one is picked; the menu has them all.
`TestToComputer` asks a real model for sessions on the Mac: Haiku found every one. The local Qwen3.5 4B mostly
finds the session but often picks the wrong action (looks instead of sending): 2 of 8.

**Forks and sleeping sessions (Dec 29).** `claude agents --json` lists only sessions Claude is running, and not where one
came from. `target/local/claude/family.go` reads that from Claude Desktop's own records (undocumented; without them only the
open ones are listed): a fork is under the first of its family that isn't archived, and all that were used in the last 14 days are
listed. The menu folds the sleeping ones away, and Shalom's model gets the last 8 by name.

**Claude Desktop isn't needed (Dec 29).** A session nobody has open is continued with `claude -p --resume` in its folder
(`target/local/claude/wake.go`): same conversation, in the permission mode and with the extra folders the session has in Claude Desktop ("never ask" becomes auto), else with the owner's settings. Its approvals and questions come to Ask Shalom (`--permission-prompt-tool stdio`, as the Agent SDK does it): Approve, Not
yet, or words. It goes on when the app is closed; an approval nobody can give then counts as a no. When you open one in
Claude while Ask Shalom is going on with it, there is one row, yours, messages go there, and Ask Shalom's run ends as soon as
it would ask something. One that is open in
Claude is never continued that way: a second Claude on an open conversation isn't seen by the first, and what it was told
drops out once the first goes on (tried Dec 29).

**Ask Shalom Link (Dec 29).** For those, `target/local/claude/link` is a small Claude Code plugin that takes the messages the app
leaves in `~/.shalom/claude/<id>.in`. Settings installs it by copying it to `~/.claude/skills/ask-shalom-link` (`link.go`), from where
Claude loads it into every session it starts. The voice extension for Claude itself is another project, in its own repo.
Checked with throwaway sessions of Claude Code, also the build Claude Desktop runs; not yet inside Claude Desktop.

Checked: `LOCAL_WAKE=1 go test ./target/local/claude -run TestWakeForReal`, and once with a session of Claude Desktop, which then
had both messages. Not checked: Desktop opening a session while Ask Shalom's turn is still at work.

**Files of this computer (Dec 29).** `target.Here`: a file opens only when the session mentions it, relative to the folder it
works in, and never from a folder for settings or sign-ins, also through a link. "Open in browser" opens the file itself.
