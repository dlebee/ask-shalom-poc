package backend_test

import (
	"path/filepath"
	"testing"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/app/internal/fake"
	"github.com/dlebee/ask-shalom-poc/shalom"
)

type bigModel struct{ shalom.Model }

func (bigModel) Name() string                      { return "big" }
func (bigModel) Capabilities() shalom.Capabilities { return shalom.Capabilities{ContextTokens: 200000} }

// Picking a model in Settings changes the one Shalom uses; an unknown pick keeps the default.
func TestPickModel(t *testing.T) {
	w := fake.Wiring(true)
	w.Models = []backend.ModelChoice{{ID: "small", Label: "Small"}, {ID: "big", Label: "Big"}}
	small := w.Model
	w.NewModel = func(id string) (shalom.Model, error) {
		if id == "big" {
			return bigModel{small}, nil
		}
		return small, nil
	}
	b, err := backend.New(w, filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	for pick, want := range map[string]int{"big": 200000, "gone": small.Capabilities().ContextTokens, "small": small.Capabilities().ContextTokens} {
		v := b.Info().Settings.Voice
		v.Model = pick
		if _, err := b.SetVoice(v); err != nil {
			t.Fatal(err)
		}
		if got := b.ShalomContext().Max; got != want {
			t.Errorf("%s: context %d, want %d", pick, got, want)
		}
	}
}
