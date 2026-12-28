package backend_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"github.com/dlebee/ask-shalom-poc/app/internal/fake"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
)

type bigModel struct{ shalom.Model }

func (bigModel) Name() string                      { return "big" }
func (bigModel) Capabilities() shalom.Capabilities { return shalom.Capabilities{ContextTokens: 200000} }

// Picking a model changes the one Shalom uses, now and at the next start; one that can't be had keeps
// what there was.
func TestPickModel(t *testing.T) {
	w := fake.Wiring(true)
	small := w.Model
	w.NewModel = func(p session.ModelPick) (shalom.Model, func(), error) {
		if p.Model != "big" {
			return nil, nil, errors.New("no such model")
		}
		return bigModel{small}, func() {}, nil
	}
	file := filepath.Join(t.TempDir(), "settings.json")
	open := func() *backend.Backend {
		b, err := backend.New(w, file)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := open()
	if _, err := b.SetShalomModel(session.ModelPick{Model: "gone"}); err == nil || b.Info().ModelName != small.Name() {
		t.Errorf("%v, %s", err, b.Info().ModelName)
	}
	if _, err := b.SetShalomModel(session.ModelPick{Model: "big"}); err != nil || b.ShalomContext().Max != 200000 {
		t.Errorf("%v, %d", err, b.ShalomContext().Max)
	}
	if n := open().Info().ModelName; n != "big" {
		t.Errorf("after a restart: %s", n)
	}
	if err := os.WriteFile(file, []byte(`{"voice":{"model":"big"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if n := open().Info().ModelName; n != "big" {
		t.Errorf("from the old place: %s", n)
	}
}
