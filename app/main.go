// Ask Shalom desktop: talk to Shalom, which routes to your coding agents on your targets.
package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/app/internal/desktop"
	"github.com/dlebee/ask-shalom-poc/app/internal/door"
	"github.com/dlebee/ask-shalom-poc/app/internal/fake"
	"github.com/dlebee/ask-shalom-poc/app/internal/gptlive"
	"github.com/dlebee/ask-shalom-poc/app/internal/localvoice"
	"github.com/dlebee/ask-shalom-poc/app/internal/presence"
	"github.com/dlebee/ask-shalom-poc/app/internal/simulator/hand"
	"github.com/dlebee/ask-shalom-poc/app/internal/usage"
	"github.com/dlebee/ask-shalom-poc/app/internal/vault"
	_ "github.com/dlebee/ask-shalom-poc/program/claude"
	_ "github.com/dlebee/ask-shalom-poc/program/grok"
	"github.com/dlebee/ask-shalom-poc/shalom/memory"
	"github.com/dlebee/ask-shalom-poc/shalom/models"
	"github.com/dlebee/ask-shalom-poc/target"
	_ "github.com/dlebee/ask-shalom-poc/target/kevaso"
	_ "github.com/dlebee/ask-shalom-poc/target/kubernetes"
	"github.com/dlebee/ask-shalom-poc/target/local/claude"
	"github.com/dlebee/ask-shalom-poc/target/local/openmodels"
)

//go:embed all:frontend/dist
var assets embed.FS

// wiring is the one switch between fake and real data: ASKSHALOM_DATA=fake (fake targets,
// empty), demo (fake targets with agents and sessions) or real, the default (the registered target
// platforms, the config files on this machine, Shalom's model from shalom/models, default local
// Qwen, or $ASK_SHALOM_MODEL, this device's conversation memory, and speech on this Mac).
func wiring() backend.Wiring {
	switch os.Getenv("ASKSHALOM_DATA") {
	case "demo":
		w := fake.Wiring(true)
		if os.Getenv("ASKSHALOM_VOICE") == "local" { // demo agents, real ears
			v := localVoice()
			w.Voice, w.Live = v, gptlive.New(v)
		}
		return w
	case "fake":
		return fake.Wiring(false)
	default:
		_ = os.Setenv("ASK_SHALOM_INSIDE", "1") // Shalom's own Claude is no session to send messages to
		spec := models.Default()
		model, _, err := models.New(spec)
		if err != nil {
			log.Fatal(err)
		}
		dir, err := os.UserConfigDir()
		if err != nil {
			log.Fatal(err)
		}
		mem, err := memory.Open(filepath.Join(dir, "Ask Shalom", "memory"), memory.DeviceID())
		if err != nil {
			log.Fatal(err)
		}
		voice := localVoice()
		return backend.Wiring{
			Mode: "real", Open: target.Open, Discover: backend.FileDiscoverer{}, Programs: backend.RegisteredPrograms,
			Model: model, Memory: mem, Voice: voice, Live: gptlive.New(voice), Vault: vault.New(),
			ClaudeDir: claude.ClaudeDir(), Elsewhere: presence.Elsewhere, ShowApp: desktop.This().Show, Reveal: desktop.Reveal,
			Choices: models.List, NewModel: models.Pick, Ollama: models.Ollama, Background: models.Background, Usage: usage.Read, Servers: openmodels.Here(),
		}
	}
}

// localVoice hears and speaks on this Mac. ASKSHALOM_VOICE_FILES (WAV files, 16 kHz mono) replaces the
// microphone, and what would be spoken is then written next to the first one, for tests.
func localVoice() *localvoice.Voice {
	dir, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	dir = filepath.Join(dir, "Ask Shalom", "models")
	if d := os.Getenv("ASKSHALOM_VOICE_MODELS"); d != "" {
		dir = d
	}
	if f := filepath.SplitList(os.Getenv("ASKSHALOM_VOICE_FILES")); len(f) > 0 {
		return localvoice.New(dir, localvoice.FileSource{Paths: f}, localvoice.FilePlayer{Dir: filepath.Dir(f[0])})
	}
	var mic localvoice.Source
	if home, err := os.UserHomeDir(); err == nil {
		mic = localvoice.MicAlone(filepath.Join(home, ".shalom", "voice", "lock"))
	}
	return localvoice.New(dir, mic, nil)
}

func settingsPath(mode string) string {
	if p := os.Getenv("ASKSHALOM_SETTINGS"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	name := "settings.json"
	if mode != "real" {
		name = "settings-" + mode + ".json"
	}
	return filepath.Join(dir, "Ask Shalom", name)
}

func main() {
	home, _ := door.Dir()
	if len(os.Args) > 1 && os.Args[1] == "terminal" { // a session wants one: the app that is open has it
		os.Exit(door.Call(home, os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "pane" {
		os.Exit(door.Pane(home, os.Args[2:], os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "fork" {
		os.Exit(door.StartFork(home, os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "sessions" {
		os.Exit(door.Others(home, os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "ask" {
		os.Exit(door.AskOther(home, os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	if len(os.Args) == 4 && os.Args[1] == hand.Command { // the app's own helper for one of Apple's simulators
		os.Exit(hand.Run(os.Args[2], os.Args[3]))
	}
	w := wiring()
	var window *application.WebviewWindow
	if home, err := os.UserHomeDir(); err == nil && w.Mode == "real" {
		w.CallsFile = filepath.Join(home, ".shalom", "statistics", "calls.json")
	}
	if w.Door = os.Getenv("ASKSHALOM_DOOR"); w.Mode == "real" {
		w.Door = home
	}
	w.Front = func() {
		if window != nil {
			window.UnMinimise()
			window.Focus()
		}
	}
	w.Window = func() unsafe.Pointer {
		if window == nil {
			return nil
		}
		return window.NativeWindow()
	}
	be, err := backend.New(w, settingsPath(w.Mode))
	if err != nil {
		log.Fatal(err)
	}
	app := application.New(application.Options{
		Name:        "Ask Shalom",
		Description: "Talk to Shalom; it routes to your coding agents",
		Services:    []application.Service{application.NewService(be)},
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Ask Shalom",
		Width:     1384,
		Height:    844,
		MinWidth:  1024,
		MinHeight: 640,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 48,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(0xFA, 0xF7, 0xF0),
		URL:              "/" + os.Getenv("ASKSHALOM_START"),
	})
	stayAwake()
	takeDrops(be.Dropped)
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
