// Package pictures keeps what the user pastes into a message. The message names the file, in words that a
// coding agent acts on, and whoever can look at pictures finds it by them.
package pictures

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Mark is what a message has for each (Pictures.tsx writes the same).
var Mark = regexp.MustCompile(`\s*\[picture, open it to see it: ([^\]\n]+)\]`)

func mark(path string) string { return "[picture, open it to see it: " + path + "]" }

// Most is the largest one taken, in bytes.
const Most = 8 << 20

const keep = 30 * 24 * time.Hour

// Dir is where Shalom's own are: with those for sessions on this computer.
var Dir = func() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".shalom", "pictures")
}

// Save puts one in dir, for the owner only. Old ones go.
func Save(dir, name string, data []byte, now time.Time) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	old, _ := filepath.Glob(filepath.Join(dir, "20*-*-*.*"))
	for _, f := range old {
		if st, err := os.Lstat(f); err == nil && st.Mode().IsRegular() && now.Sub(st.ModTime()) > keep {
			_ = os.Remove(f)
		}
	}
	at := filepath.Join(dir, filepath.Base(name))
	return at, os.WriteFile(at, data, 0o600)
}

// In are the paths a text names.
func In(text string) (out []string) {
	for _, m := range Mark.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

// Only has text name just these.
func Only(text string, paths []string) string {
	text = strings.TrimSpace(Mark.ReplaceAllString(text, ""))
	for _, p := range paths {
		text = strings.TrimSpace(text + " " + mark(p))
	}
	return text
}

// Open reads one of Dir, and nothing else.
func Open(path string) (data []byte, mime string, err error) {
	dir := Dir()
	if dir == "" || filepath.Dir(path) != dir || filepath.Clean(path) != path {
		return nil, "", fmt.Errorf("%s isn't a picture sent to Shalom", filepath.Base(path))
	}
	st, err := os.Lstat(path)
	if err != nil {
		return nil, "", err
	}
	if !st.Mode().IsRegular() || st.Size() > Most {
		return nil, "", fmt.Errorf("%s isn't a picture", st.Name())
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	if data, err = io.ReadAll(io.LimitReader(f, Most)); err != nil {
		return nil, "", err
	}
	if mime = http.DetectContentType(data); !strings.HasPrefix(mime, "image/") {
		return nil, "", fmt.Errorf("%s isn't a picture", st.Name())
	}
	return data, mime, nil
}
