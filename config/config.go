// Package config is the client's only stored state: the targets it knows, as refs (name, platform,
// config file, context). Everything else is read live from the targets.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/dlebee/ask-shalom-poc/target"
)

// EnvPath overrides where the file lives (tests, demos, several profiles).
const EnvPath = "ASK_SHALOM_CONFIG"

type File struct {
	Targets []target.Ref `json:"targets"`
}

// Dir is the client's folder under the user's config dir, e.g. ~/Library/Application Support/ask-shalom.
func Dir() (string, error) {
	if p := os.Getenv(EnvPath); p != "" {
		return filepath.Dir(p), nil
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "ask-shalom"), nil
}

// Path is the targets file.
func Path() (string, error) {
	if p := os.Getenv(EnvPath); p != "" {
		return p, nil
	}
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "targets.json"), nil
}

// Load reads the file; a missing file is an empty config.
func Load() (*File, error) {
	p, err := Path()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return &File{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	return &f, nil
}

// Save writes the file atomically, readable by the user only.
func (f *File) Save() error {
	p, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	sort.Slice(f.Targets, func(i, j int) bool { return f.Targets[i].Name < f.Targets[j].Name })
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Put adds or replaces a target by name.
func (f *File) Put(r target.Ref) {
	for i := range f.Targets {
		if f.Targets[i].Name == r.Name {
			f.Targets[i] = r
			return
		}
	}
	f.Targets = append(f.Targets, r)
}

// Remove drops a target by name; false if it wasn't there.
func (f *File) Remove(name string) bool {
	for i := range f.Targets {
		if f.Targets[i].Name == name {
			f.Targets = append(f.Targets[:i], f.Targets[i+1:]...)
			return true
		}
	}
	return false
}

func (f *File) Get(name string) (target.Ref, bool) {
	for _, r := range f.Targets {
		if r.Name == name {
			return r, true
		}
	}
	return target.Ref{}, false
}
