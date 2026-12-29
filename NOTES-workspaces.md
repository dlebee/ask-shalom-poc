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
- The merge with `this-mac`. Both add `Workspace` to `SessionView` and `SessionCard` (the same lines), and
  `canStart` in `workspaces.ts` reads its `computer` field to leave out "New session in" there.
