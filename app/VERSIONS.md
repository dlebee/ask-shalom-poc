# Versions

Checked on 2026-12-27, never from memory.

| Piece | Version | Where it was checked |
|---|---|---|
| Go | 1.27.5 (`go.mod`: `go 1.27`, `toolchain go1.27.5`) | `https://go.dev/dl/?mode=json` lists go1.27.5 first; release announced 2026-12-08 |
| Wails | v3.2.0 (CLI `wails3` and `github.com/wailsapp/wails/v3`) | `gh release list -R wailsapp/wails`: v3.2.0 marked Latest (2026-12-23); `go list -m github.com/wailsapp/wails/v3@latest` = v3.2.0. v3.3.0 is nightly only. |
| @wailsio/runtime | 3.2.0 | `npm view @wailsio/runtime dist-tags` (latest) |
| Preact | 11.3.0 | `npm view preact dist-tags` (latest; 10.x is no longer latest) |
| Vite | 8.4.6 | `npm view vite dist-tags` (latest) |
| @preact/preset-vite | 2.10.6 | `npm view @preact/preset-vite dist-tags` (latest) |
| TypeScript | 7.1.2 | `npm view typescript dist-tags.latest` |
| create-vite | 9.4.2 | `npm view create-vite version` |
| Fonts | @fontsource/rubik 6.0.0, heebo 6.0.0, jetbrains-mono 6.0.1 | `npm install …@latest` (bundled so the app works offline) |

## How it was scaffolded

1. `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0`
2. `wails3 init -n app -t vanilla …` (Wails v3.2.0 has no Preact template: react, svelte, vue, vanilla, ios)
3. Frontend replaced with `npm create vite@latest frontend -- --template preact-ts`, then the Wails
   pieces put back: `@wailsio/runtime`, its Vite plugin (`wails('./bindings')`), port 9245, and the
   `build:dev` script the Wails Taskfile calls.
4. Dependencies added with `npm install …@latest` and `go get`, never typed into manifests.
