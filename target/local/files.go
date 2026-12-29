package local

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/dlebee/ask-shalom-poc/files"
	"github.com/dlebee/ask-shalom-poc/target"
)

// ReadHere reads a file for the owner to look at. Whoever calls it has checked that the session mentions it.
func (c *client) ReadHere(ctx context.Context, name, path string, limit int) (string, []byte, error) {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return "", nil, err
	}
	var at []string
	switch rest, ok := strings.CutPrefix(path, "~/"); {
	case ok:
		at = []string{filepath.Join(c.c.home, rest)}
	case filepath.IsAbs(path):
		at = []string{filepath.Clean(path)}
	default:
		at = []string{filepath.Join(r.cwd, path), filepath.Join(r.dir, path)}
	}
	for _, p := range at {
		p, err := filepath.EvalSymlinks(p)
		if err != nil {
			continue
		}
		if files.Secret(p) { // also where a link leads
			return "", nil, errors.New("that file is in a folder for settings or sign-ins, so it isn't shown here")
		}
		st, err := os.Stat(p)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		if st.Size() > int64(limit) {
			return "", nil, target.ErrTooBig
		}
		f, err := os.Open(p)
		if err != nil {
			return "", nil, errors.New("this Mac doesn't let Ask Shalom read that file")
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, int64(limit)))
		return p, b, err
	}
	return "", nil, target.ErrNoFile
}
