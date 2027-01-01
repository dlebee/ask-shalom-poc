package here

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/dlebee/ask-shalom-poc/files"
	"github.com/dlebee/ask-shalom-poc/target"
)

// Read reads a file for the owner to look at; one that isn't a full path is looked for in dirs. Whoever calls it has
// checked that the session mentions it. Of one that is too big it still tells where it is.
func Read(home string, dirs []string, path string, limit int) (string, []byte, error) {
	var at []string
	switch rest, ok := strings.CutPrefix(path, "~/"); {
	case ok:
		at = []string{filepath.Join(home, rest)}
	case filepath.IsAbs(path):
		at = []string{filepath.Clean(path)}
	default:
		for _, d := range dirs {
			at = append(at, filepath.Join(d, path))
		}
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
			return p, nil, target.ErrTooBig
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
