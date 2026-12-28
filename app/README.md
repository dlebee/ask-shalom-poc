# Ask Shalom desktop (POC)

Wails v3 + Go + Preact. Talk to Shalom; it routes to your agents on your targets. Versions and how
they were checked: [VERSIONS.md](VERSIONS.md). Screens: [screenshots/](screenshots/).

## Run

```bash
wails3 dev
```

```bash
wails3 build && ./bin/ask-shalom
```

## Fake or real data: one switch

`ASKSHALOM_DATA` picks the wiring in `main.go`:

- `fake`: fake targets with nothing on them, sample config files, fake Shalom model and voice.
- `demo`: the same, with agents and sessions already running.
- `real` (default): `target.Open` (the platforms registered by `target/kevaso`, `target/kubernetes` once they land)
  and the real config files in `~/.kevaso` and `~/.kube`. Shalom's model and voice stay stubs until
  the `shalom` package ships them.

Settings live in `~/Library/Application Support/Ask Shalom/settings[-fake|-demo].json`
(`ASKSHALOM_SETTINGS` overrides). They hold only target refs, theme and voice choices.

## Layout

```
main.go                   wiring switch, window
internal/backend/         the one service the UI calls; talks only to target and shalom interfaces
  backend.go              targets, agents, chat, live pane, refresh loop and "it's done" notices
  assistant.go            Shalom's tool loop over shalom.Model, with the MCP tool names
  fleet.go                open targets, agents and sessions read live
  voice.go                push to talk and live call over shalom.Voice
  wiring.go, store.go     the switch's types, real config discovery, settings file
internal/fake/            fake target platform, keyword-routing model, memory, stub voice
frontend/src/             Preact screens: Empty, Settings (Targets, Voice), CreateAgent, Main, Talk
```

When the shalom package ships its router, `assistant.go` becomes a call into it; when real
targets register, run with `ASKSHALOM_DATA=real` (and blank-import them in `main.go`).

## Screenshots

`screenshots/` holds every screen in light and dark, taken from the server-mode build
(`go build -tags server,production`: the same Go backend and frontend served over HTTP) with
headless Chrome at 1440×900, because this Mac's terminal has no Screen Recording permission for
capturing the native window. Start routes for screenshots: `ASKSHALOM_START='?theme=dark#/main'`
(`#/settings/targets`, `#/settings/voice`, `#/create`, `#/talk`, `#/call`).
