package claude

import (
	"path/filepath"

	"github.com/dlebee/ask-shalom-poc/pictures"
)

func (c *claude) pictures() string { return filepath.Join(filepath.Dir(c.mods), "pictures") }

// WritePicture saves one next to what the link uses.
func (p *Program) WritePicture(name string, data []byte) (string, error) {
	return pictures.Save(p.c.pictures(), name, data, p.c.now())
}
