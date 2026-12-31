// Package desktop brings the programs of this Mac before the user, by what they call them.
package desktop

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// App is a program with windows.
type App struct {
	Name string
	Path string // of its .app
}

// Desktop is what is open and what could be.
type Desktop struct {
	Open      func() []App // those running
	Installed func() []App
	Front     func(App) error // starts it when it isn't running
}

// filler are words that say what it is, not which.
var filler = map[string]bool{"the": true, "my": true, "app": true, "application": true, "program": true, "software": true, "window": true, "tool": true, "a": true}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func meant(s string) []string {
	all := words(s)
	if w := slices.DeleteFunc(slices.Clone(all), func(x string) bool { return filler[x] }); len(w) > 0 {
		return w
	}
	return all
}

// fit is how well a name is what was said: 3 it is, 2 all that was said is in it, 1 so written together or in part, 0 not.
func fit(name, said string) int {
	n, s := meant(name), meant(said)
	if len(s) == 0 {
		return 0
	}
	nn, ss := strings.Join(n, ""), strings.Join(s, "")
	switch {
	case nn == ss:
		return 3
	case !slices.ContainsFunc(s, func(x string) bool { return !slices.Contains(n, x) }):
		return 2
	case len(ss) > 2 && strings.Contains(nn, ss):
		return 1
	}
	return 0
}

// best are those that fit best.
func best(apps []App, said string) (out []App) {
	top := 1
	for _, a := range apps {
		switch f := fit(a.Name, said); {
		case f > top:
			top, out = f, []App{a}
		case f == top && !slices.ContainsFunc(out, func(o App) bool { return o.Path == a.Path }):
			out = append(out, a)
		}
	}
	return out
}

func names(apps []App) string {
	n := make([]string, len(apps))
	for i, a := range apps {
		n[i] = a.Name
	}
	slices.SortFunc(n, func(x, y string) int { return cmp.Compare(strings.ToLower(x), strings.ToLower(y)) })
	return strings.Join(slices.Compact(n), ", ")
}

// Show brings one to the front. One that isn't running is only started with start. It says which it was.
func (d Desktop) Show(said string, start bool) (string, error) {
	if len(words(said)) == 0 {
		return "", errors.New("say which program")
	}
	open := d.Open()
	fits := best(open, said)
	if len(fits) == 0 {
		if fits = best(d.Installed(), said); len(fits) == 1 && !start {
			return "", fmt.Errorf("%s isn't open. Ask the user whether to start it", fits[0].Name)
		}
	}
	switch len(fits) {
	case 0:
		return "", fmt.Errorf("no program is called %q. Open now: %s. If one of these is clearly meant, use its name; else ask the user", said, names(open))
	case 1:
		return fits[0].Name, d.Front(fits[0])
	}
	return "", fmt.Errorf("it could be %s. Ask the user which", names(fits))
}
