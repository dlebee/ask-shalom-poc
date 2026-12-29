package local

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/dlebee/ask-shalom-poc/target"
)

const keepPictures = 30 * 24 * time.Hour

func (c *claude) pictures() string { return filepath.Join(filepath.Dir(c.mods), "pictures") }

// WritePicture implements target.Writer: next to what the link uses, for the owner only. Old ones go.
func (t *Target) WritePicture(_ context.Context, ref target.AgentRef, name string, data []byte) (string, error) {
	if err := t.known(ref); err != nil {
		return "", err
	}
	dir := t.c.pictures()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	old, _ := filepath.Glob(filepath.Join(dir, "20*-*-*.*"))
	for _, f := range old {
		if st, err := os.Lstat(f); err == nil && st.Mode().IsRegular() && t.c.now().Sub(st.ModTime()) > keepPictures {
			_ = os.Remove(f)
		}
	}
	at := filepath.Join(dir, filepath.Base(name))
	return at, os.WriteFile(at, data, 0o600)
}
