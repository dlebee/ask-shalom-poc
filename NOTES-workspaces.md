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
