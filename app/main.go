// Ask Shalom desktop: talk to Shalom, which routes to your coding agents on your targets.
package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/app/internal/fake"
	"github.com/dlebee/ask-shalom-poc/target"
)

//go:embed all:frontend/dist
var assets embed.FS

// wiring is the one switch between fake and real data: ASKSHALOM_DATA=fake (default: fake
// targets, empty), demo (fake targets with agents and sessions) or real (the registered target
// platforms and the config files on this machine; Shalom's model and voice stay stubs until the
// shalom package ships them).
func wiring() backend.Wiring {
	switch os.Getenv("ASKSHALOM_DATA") {
	case "demo":
		return fake.Wiring(true)
	case "real":
		f := fake.Wiring(false)
		return backend.Wiring{
			Mode: "real", Open: target.Open, Discover: backend.FileDiscoverer{}, Programs: backend.RegisteredPrograms,
			Model: f.Model, Memory: f.Memory, Voice: f.Voice, Models: f.Models,
		}
	}
	return fake.Wiring(false)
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
