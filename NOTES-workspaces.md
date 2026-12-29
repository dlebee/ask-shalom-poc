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
`LOCAL_LIST=1` and `LOCAL_SEND=<mod folder>` run the first two again (`go test ./target/local -v`).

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
