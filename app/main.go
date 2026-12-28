// Ask Shalom desktop: talk to Shalom, which routes to your coding agents on your targets.
package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/app/internal/fake"
	"github.com/dlebee/ask-shalom-poc/app/internal/localvoice"
	_ "github.com/dlebee/ask-shalom-poc/program/claude"
	_ "github.com/dlebee/ask-shalom-poc/program/grok"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/cli"
	"github.com/dlebee/ask-shalom-poc/shalom/memory"
	"github.com/dlebee/ask-shalom-poc/shalom/models"
	"github.com/dlebee/ask-shalom-poc/target"
	_ "github.com/dlebee/ask-shalom-poc/target/kevaso"
	_ "github.com/dlebee/ask-shalom-poc/target/kubernetes"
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
			w.Voice = localVoice()
		}
		return w
	case "fake":
		return fake.Wiring(false)
	default:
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
		return backend.Wiring{
			Mode: "real", Open: target.Open, Discover: backend.FileDiscoverer{}, Programs: backend.RegisteredPrograms,
			Model: model, Memory: mem, Voice: localVoice(),
			Models: modelChoices(spec, model.Name()),
			NewModel: func(id string) (shalom.Model, error) {
				if id == spec {
					return model, nil
				}
				m, _, err := models.New(id)
				return m, err
			},
		}
	}
}

// modelChoices are what Shalom can think with: the default, and Claude where its CLI is installed.
func modelChoices(spec, name string) []backend.ModelChoice {
	label := name
	if strings.HasPrefix(name, "ollama:") {
		label = strings.TrimPrefix(name, "ollama:") + ", on this Mac"
	}
	out := []backend.ModelChoice{{ID: spec, Label: label}}
	if cli.Installed(cli.Claude) && !strings.HasPrefix(spec, "claude") {
		out = append(out, backend.ModelChoice{ID: "claude:haiku", Label: "Claude Haiku, with your Claude sign-in"})
	}
	return out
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
	return localvoice.New(dir, nil, nil)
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
	w := wiring()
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
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Ask Shalom",
		Width:     1384,
		Height:    844,
		MinWidth:  1024,
		MinHeight: 640,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 60,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(0xFA, 0xF7, 0xF0),
		URL:              "/" + os.Getenv("ASKSHALOM_START"),
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
