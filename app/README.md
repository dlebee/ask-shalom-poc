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
  and the real config files in `~/.kevaso` and `~/.kube`. Voice runs on this Mac (see below).

Press a model's name to change it: Shalom's own (Ollama models on this Mac with a context size, or the `claude` and
`cursor-agent` CLIs when installed), or one session's (model, context size, effort; that session only). A new
agent or session can start on a model of its own.

Settings live in `~/Library/Application Support/Ask Shalom/settings[-fake|-demo].json`
(`ASKSHALOM_SETTINGS` overrides). They hold only target refs, theme and voice choices.

## Open models

**Add a target › Open models** shows the sessions of OpenCode (`brew install opencode`) on this Mac. Their models are those of the
servers you add there, by address and key, and of this Mac's Ollama. The addresses are in `~/.shalom/opencode/servers.json`, the
keys in the keychain (`target/local/openmodels`). OpenCode gets both when it starts, so its own configuration stays as it is, and it
asks before it changes a file or runs a command (`target/local/acpagent/opencode.go`). A server of your own in Kevaso:
[deploy/model](../deploy/model/README.md).

## Sessions that write to each other

A session run by Ask Shalom can list the other sessions on this Mac (`~/.shalom/sessions`), also those that are asleep and those of other
programs, and give one a message and wait for its answer (`~/.shalom/ask`, `internal/backend/others.go`). The other one is told
that a session wrote it, not the user.

For sessions on the user's other computers there is **Reach my other computers** in a session's menu, off until picked. It connects
that session to Claude's Remote Control (`target/local/claude/remote.go`), which also puts it within reach of claude.ai and the
Claude app. While it is connected it stays for up to an hour after its last answer, so that others can write to it.

## Statistics

What Claude Code, ChatGPT (Codex) and Grok Build used on this Mac, counted from the files they keep: only numbers and the names of sessions are kept, in `~/.shalom/statistics`, and they stay when a conversation is deleted. Calls with GPT Live are measured by the app itself: how long each was, and the ChatGPT plan's percentage just before and a minute after. OpenAI doesn't tell what calls take apart from the rest.

## Programs of the Mac

Ask Shalom to show a program ("show the office software", "bring Ask Shalom to the front") and it comes forward (`internal/desktop`).
One that isn't open is only started when you say so.

## Voice

A call belongs to no chat: "Talk to Shalom" in the top bar starts one for all agents, and it has a strip under the
top bar on every screen. Every answer is said once: by the call that waits for it, else by the watcher (`refresh`), which puts
news from several agents that comes together into one update (`gather`). Answers show what they took: hearing you, routing, and
the agent's own work.

`internal/localvoice` listens with the microphone, finds pauses (0.6 s), turns speech into text with
whisper.cpp and speaks with the system's voice. The bundle carries its own Whisper (`build/darwin/whisper.sh`); the app downloads the
speech model (191 MB) into `~/Library/Application Support/Ask Shalom/models` when you first use it.
It can listen to one person only (experiment E025): `person.go` learns a voice from 20 s of reading and keeps 384
numbers in `~/Library/Application Support/Ask Shalom/my-voice.json`, never the sound. Each sentence is checked
against them (ERes2Net, through sherpa-onnx); when someone talks over the owner, a second model (REAL-TSE BSRNN, Core
ML) pulls their voice out first. That model's checkpoint has no clear licence: settle it before shipping. Kokoro 82M
gives the natural speakers. Both are downloads in Settings › Voice (85 and 350 MB).

Without a microphone: `ASKSHALOM_DATA=demo ASKSHALOM_VOICE=local ASKSHALOM_VOICE_FILES=a.wav:b.wav` (16 kHz
mono) hears those files and writes what it would say next to the first one. The hearing tests run with
`SHALOM_VOICE_MODELS=<folder with the models> go test ./internal/localvoice`.

## Tools beside a session

A session on this Mac has a **Tools** button: tabs to the right of the conversation, kept per session while the app is
open.

- **Files** (`internal/folder`): the session's folder, following git. Nothing outside it opens from there, also not
  through a link; files that may hold a sign-in or a key stay closed.
- **Terminals** (`internal/runs`): your shell in that folder. They go on while you look at another session.
- **Web pages** (`internal/browser`): a native web view laid over the panel, with a configuration of its own, so a page
  has no way to the app's Go side, its addresses or files. Cookies are per session and gone when the app closes. No
  downloads, uploads, camera or microphone; "Open outside" is for those. Only in the app itself, not in server mode.
  `ASKSHALOM_NATIVE_TEST=1 go test ./internal/browser` has a page try to break out, in a real window off the screen.
- **Simulator** (`internal/simulator`): iPhones through `xcrun simctl`, Androids through `adb` and `emulator`, tapped,
  swiped and typed on in the panel. An Android's picture is one screenshot after the other. Apple's tools can't touch, so
  for iPhones the app starts itself once more as a small helper (`internal/simulator/hand`), which uses the private parts
  Apple's own Simulator is made of: the picture comes as it changes, and a drag follows your finger. Those parts can change
  with an Xcode. Then the helper fails alone, and iPhones are only looked at here and tapped in Apple's own window.
  How these parts work was learned from [idb](https://github.com/facebook/idb) and
  [serve-sim](https://github.com/EvanBacon/serve-sim); no code is taken from them.
  `ASKSHALOM_IPHONE=<UDID>` (of one made for it: `xcrun simctl create`) or `ASKSHALOM_AVD=<name>` with `go test -run ForReal -v ./internal/simulator` uses a real one.

## Layout

```
main.go                   wiring switch, window
internal/backend/         the one service the UI calls; talks only to target and shalom interfaces
  backend.go              targets, agents, chat, live pane, refresh loop and "it's done" notices
  assistant.go            Shalom's tool loop over shalom.Model, with the MCP tool names
  fleet.go                open targets, agents and sessions read live
  voice.go                click to talk, live calls and reading aloud, for Shalom, an agent or a session
  spoken.go               what is said aloud: a session's last answer, shortened
  tools.go                the tools beside a session of this Mac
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
