// Package here is what the programs on this computer have in common: the folders their sessions work in, the files the
// owner looks at, and what sessions wrote on their panes.
package here

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dlebee/ask-shalom-poc/session"
)

// Within: path is dir, or in it.
func Within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/")
}

// NameDirs names each folder after its last part; where two share that, their parents tell them apart.
func NameDirs(dirs map[string]string, home string) {
	count := map[string]int{}
	for d := range dirs {
		count[filepath.Base(d)]++
	}
	for d := range dirs {
		n := filepath.Base(d)
		switch {
		case d == home:
			n = session.DefaultWorkspace
		case count[n] > 1 || n == session.DefaultWorkspace:
			n += " (" + strings.TrimPrefix(strings.TrimPrefix(filepath.Dir(d), home), "/") + ")"
		}
		dirs[d] = n
	}
}

// Real is the one path of a folder that links lead to by several.
func Real(dir string) string {
	if p, err := filepath.EvalSymlinks(dir); err == nil {
		return p
	}
	return filepath.Clean(dir)
}

// Project is the folder a session's work belongs to: the git project dir is in, the main one for a
// worktree, else dir itself. A home folder kept in git is no project.
func Project(dir, home string) string {
	for d := dir; d != home && d != filepath.Dir(d); d = filepath.Dir(d) {
		st, err := os.Lstat(filepath.Join(d, ".git"))
		if err != nil {
			continue
		}
		if st.IsDir() {
			return d
		}
		// A worktree's .git is a file: "gitdir: /main/.git/worktrees/name".
		b, _ := os.ReadFile(filepath.Join(d, ".git"))
		g := strings.TrimSpace(strings.TrimPrefix(string(b), "gitdir:"))
		if !filepath.IsAbs(g) {
			g = filepath.Join(d, g)
		}
		if main, _, ok := strings.Cut(filepath.ToSlash(filepath.Clean(g)), "/.git/worktrees/"); ok {
			return Real(main)
		}
		return d
	}
	return dir
}

// IsWorktree: dir is in a git worktree, not in the main folder of its project.
func IsWorktree(dir, home string) bool {
	for d := dir; d != home && d != filepath.Dir(d); d = filepath.Dir(d) {
		if st, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return !st.IsDir()
		}
	}
	return false
}

// Origin is the remote a project was cloned from, without credentials, "" when there is none.
func Origin(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil {
		return ""
	}
	in := false
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[") {
			in = l == `[remote "origin"]`
			continue
		}
		if k, u, ok := strings.Cut(l, "="); in && ok && strings.TrimSpace(k) == "url" {
			u = strings.TrimSpace(u)
			if scheme, rest, ok := strings.Cut(u, "://"); ok {
				host, path, _ := strings.Cut(rest, "/")
				u = scheme + "://" + host[strings.LastIndex(host, "@")+1:] + "/" + path
			}
			return u
		}
	}
	return ""
}

// Folder is where a session should work: a path, the name of a folder sessions are in already (all), or of one next to those or in
// the home folder. A name may be heard, not read: "ask shalom poc" is ask-shalom-poc.
func Folder(name, home string, all []session.Workspace) (string, error) {
	path := ""
	switch rest, ok := strings.CutPrefix(name, "~/"); {
	case ok:
		path = filepath.Join(home, rest)
	case filepath.IsAbs(name):
		path = filepath.Clean(name)
	case name == "" || name == session.DefaultWorkspace || name == "~":
		return home, nil
	default:
		flat := func(s string) string {
			return strings.ToLower(strings.NewReplacer("-", "", "_", "", ".", "", " ", "").Replace(s))
		}
		near := []string{home}
		for _, w := range all {
			if w.Name == name {
				return w.Path, nil
			}
			near = append(near, filepath.Dir(w.Path))
		}
		found := map[string]bool{}
		for _, w := range all {
			if flat(w.Name) == flat(name) {
				found[w.Path] = true
			}
		}
		known := len(found) > 0
		for _, d := range near {
			if known {
				break
			}
			es, _ := os.ReadDir(d)
			for _, e := range es {
				if p := filepath.Join(d, e.Name()); e.IsDir() && !strings.HasPrefix(e.Name(), ".") && flat(e.Name()) == flat(name) {
					found[p] = true
				}
			}
		}
		if len(found) == 0 {
			return "", fmt.Errorf("no folder %q is known here: say its whole path", name)
		}
		if len(found) > 1 {
			return "", fmt.Errorf("there are several folders %q here: say its whole path", name)
		}
		for path = range found {
		}
	}
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		return "", fmt.Errorf("there is no folder %s", path)
	}
	return Real(path), nil
}

// NameFor is what to call a new session: name, or the beginning of its task, and with a number where that is taken.
func NameFor(name, task string, taken func(string) bool) string {
	name = strings.Join(strings.Fields(strings.ReplaceAll(name, "/", "-")), " ")
	if name == "" {
		words := strings.Fields(strings.ReplaceAll(task, "/", "-"))
		name = strings.Join(words[:min(6, len(words))], " ")
	}
	if r := []rune(name); len(r) > 60 {
		name = strings.TrimSpace(string(r[:60]))
	}
	n := name
	for i := 2; taken(n); i++ {
		n = fmt.Sprintf("%s %d", name, i)
	}
	return n
}

// OnlyOwn says why something can't be done to the owner's own computer.
func OnlyOwn(what string) error {
	return errors.New(what + ": this is your own computer, and Ask Shalom only uses the sessions you have open on it")
}
