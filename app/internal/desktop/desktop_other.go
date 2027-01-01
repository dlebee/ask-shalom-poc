//go:build !darwin

package desktop

import "errors"

// This has nothing: only a Mac's programs can be brought forward.
func This() Desktop {
	none := func() []App { return nil }
	return Desktop{Open: none, Installed: none, Front: func(App) error { return errors.New("only on a Mac") }}
}

// Reveal needs the Finder.
func Reveal(string) error { return errors.New("only on a Mac") }
