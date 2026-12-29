package local

import (
	"context"
	"path/filepath"

	"github.com/dlebee/ask-shalom-poc/pictures"
	"github.com/dlebee/ask-shalom-poc/target"
)

func (c *claude) pictures() string { return filepath.Join(filepath.Dir(c.mods), "pictures") }

// WritePicture implements target.Writer: next to what the link uses.
func (t *Target) WritePicture(_ context.Context, ref target.AgentRef, name string, data []byte) (string, error) {
	if err := t.known(ref); err != nil {
		return "", err
	}
	return pictures.Save(t.c.pictures(), name, data, t.c.now())
}
