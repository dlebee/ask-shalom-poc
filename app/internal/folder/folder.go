// Package folder shows the folder a session works in: what is in it, what git leaves out, what changed, and the text of a
// file. Nothing outside the folder can be reached, also not through links.
package folder

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/files"
	"github.com/dlebee/ask-shalom-poc/target"
)

const (
	most     = 2000 // entries of one folder
	mostDirs = 60   // folders looked at in one go
	patience = 4 * time.Second
)

// Entry is a file or a folder.
type Entry struct {
	Name string `json:"name"`
	Path string `json:"path"` // from the session's folder, with slashes
	Dir  bool   `json:"dir,omitempty"`
	// Ignored: git leaves it out.
	Ignored bool `json:"ignored,omitempty"`
	// Closed: it may hold a sign-in or a key, or leads out of the folder, so it isn't opened here.
	Closed bool `json:"closed,omitempty"`
	// Change is new, changed or deleted, since the last commit; for a folder, that something in it is.
	Change string `json:"change,omitempty"`
}

// Dir is what is in one folder.
type Dir struct {
	Path    string  `json:"path"` // "" is the session's folder itself
	Entries []Entry `json:"entries"`
	More    int     `json:"more,omitempty"`  // so many aren't listed
	Error   string  `json:"error,omitempty"` // why it can't be read
}

// View is the folder as far as it is open.
type View struct {
	Root    string  `json:"root"`
	Dirs    []Dir   `json:"dirs"`
	Git     bool    `json:"git"`     // it is kept in git
	Changes []Entry `json:"changes"` // files, by path
}

var keys = regexp.MustCompile(`(?i)(^|/)(\.codex|\.git|\.gemini|\.npmrc|\.pypirc|\.envrc|\.git-credentials|\.password-store|id_(rsa|dsa|ecdsa|ed25519)|[^/]*\.(pem|key|p12|pfx|keychain-db))(/|$)`)

// secret says a path in the folder may hold a login or a key.
func secret(p string) bool { return files.Secret(p) || keys.MatchString(p) }

// rootOf is the real place of the session's folder.
func rootOf(dir string) (string, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err == nil {
		var st os.FileInfo
		if st, err = os.Stat(root); err == nil && !st.IsDir() {
			err = fs.ErrInvalid
		}
	}
	if err != nil || dir == "" {
		return "", errors.New("the session's folder isn't there any more")
	}
	// Claude's own worktrees are in a folder of settings, and are no settings.
	if secret(strings.Replace(root, "/.claude/worktrees/", "/worktrees/", 1)) {
		return "", errors.New("this session works in a folder for settings or sign-ins, so its files aren't shown here")
	}
	return root, nil
}

var (
	errOut    = errors.New("that isn't in the session's folder")
	errSecret = errors.New("that file may hold a sign-in or a key, so it isn't shown here")
)

// inside follows links, and gives the real path from root of what is at rel, when that is in it and may be seen.
func inside(root, rel string) (string, error) {
	if rel == "" {
		return ".", nil
	}
	if !filepath.IsLocal(rel) {
		return "", errOut
	}
	at, err := filepath.EvalSymlinks(filepath.Join(root, rel))
	if err != nil {
		return "", target.ErrNoFile
	}
	in, err := filepath.Rel(root, at)
	if err != nil || !filepath.IsLocal(in) {
		return "", errOut
	}
	if secret(filepath.ToSlash(rel)) || secret(filepath.ToSlash(in)) {
		return "", errSecret
	}
	return in, nil
}

// At is where something in the folder is, "" being the folder itself. A link is told as it is, not where it leads.
func At(dir, rel string) (string, error) {
	root, err := rootOf(dir)
	if err != nil {
		return "", err
	}
	if rel != "" && !filepath.IsLocal(rel) {
		return "", target.ErrNoFile
	}
	at := filepath.Join(root, rel)
	if _, err := os.Lstat(at); err != nil {
		return "", target.ErrNoFile
	}
	return at, nil
}

// Read reads a file that is in dir, and says where it is.
func Read(dir, rel string, limit int) (string, []byte, error) {
	top, err := rootOf(dir)
	if err != nil {
		return "", nil, err
	}
	in, err := inside(top, rel)
	if err != nil {
		return "", nil, err
	}
	root, err := os.OpenRoot(top) // it stays in there, also if a link is put in its way just now
	if err != nil {
		return "", nil, err
	}
	defer root.Close()
	st, err := root.Stat(in) // before opening it: a pipe would wait
	if err != nil || !st.Mode().IsRegular() {
		return "", nil, target.ErrNoFile
	}
	if st.Size() > int64(limit) {
		return "", nil, target.ErrTooBig
	}
	f, err := root.Open(in)
	if err != nil {
		return "", nil, errors.New("this Mac doesn't let Ask Shalom read that file")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)))
	return filepath.Join(top, in), b, err
}

// Look lists those folders in dir, "" being dir itself.
func Look(ctx context.Context, dir string, open []string) (View, error) {
	top, err := rootOf(dir)
	if err != nil {
		return View{}, err
	}
	root, err := os.OpenRoot(top)
	if err != nil {
		return View{}, errors.New("this Mac doesn't let Ask Shalom look into the session's folder")
	}
	defer root.Close()
	v := View{Root: dir, Dirs: []Dir{}, Changes: []Entry{}}
	for _, d := range open[:min(len(open), mostDirs)] {
		v.Dirs = append(v.Dirs, list(root, top, d))
	}
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	if inGit(top) {
		v.git(ctx, top)
	}
	return v, nil
}

func list(root *os.Root, top, rel string) Dir {
	d := Dir{Path: rel, Entries: []Entry{}}
	in, err := inside(top, rel)
	if err != nil {
		d.Error = err.Error()
		return d
	}
	f, err := root.Open(in)
	if err != nil {
		d.Error = "This folder can't be read."
		return d
	}
	defer f.Close()
	all, err := f.ReadDir(-1)
	if err != nil {
		d.Error = "This folder can't be read."
		return d
	}
	for _, x := range all {
		if x.Name() == ".git" || x.Name() == ".DS_Store" {
			continue
		}
		e := Entry{Name: x.Name(), Path: path.Join(rel, x.Name()), Dir: x.IsDir()}
		e.Closed = secret(e.Path)
		if x.Type()&fs.ModeSymlink != 0 && !e.Closed {
			to, err := inside(top, e.Path)
			if e.Closed = err != nil; !e.Closed {
				st, err := root.Stat(to)
				e.Dir = err == nil && st.IsDir()
			}
		}
		d.Entries = append(d.Entries, e)
	}
	slices.SortFunc(d.Entries, func(a, b Entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	if n := len(d.Entries); n > most {
		d.More, d.Entries = n-most, d.Entries[:most]
	}
	return d
}

// inGit: without a repository git isn't asked at all. On a Mac without it, asking opens a window that offers to install it.
func inGit(dir string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

// ask runs git, which only reads: it takes no locks a session could trip over, and starts no helper the folder names.
func ask(ctx context.Context, dir, in string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, "git", append([]string{"-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "-C", dir}, args...)...)
	c.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	c.Stdin = strings.NewReader(in)
	c.WaitDelay = time.Second
	var out bytes.Buffer
	c.Stdout = &out
	err := c.Run()
	return out.String(), err
}

func (v *View) git(ctx context.Context, top string) {
	prefix, err := ask(ctx, top, "", "rev-parse", "--show-prefix")
	if err != nil {
		return
	}
	v.Git = true
	prefix = strings.TrimSuffix(prefix, "\n")
	said, _ := ask(ctx, top, "", "status", "--porcelain=v1", "-z", "--untracked-files=normal", "--", ".")
	v.Changes = changes(said, prefix)
	marks := map[string]string{}
	for _, c := range v.Changes {
		marks[strings.TrimSuffix(c.Path, "/")] = c.Change
		for up := path.Dir(strings.TrimSuffix(c.Path, "/")); up != "."; up = path.Dir(up) {
			if marks[up] == "" {
				marks[up] = "changed"
			}
		}
	}
	var names strings.Builder
	for _, d := range v.Dirs {
		for _, e := range d.Entries {
			names.WriteString("./" + e.Path + "\x00")
		}
	}
	out, _ := ask(ctx, top, names.String(), "check-ignore", "-z", "--stdin") // it fails when there are none
	ignored := map[string]bool{}
	for p := range strings.SplitSeq(out, "\x00") {
		ignored[strings.TrimPrefix(p, "./")] = true
	}
	for i := range v.Dirs {
		for k := range v.Dirs[i].Entries {
			e := &v.Dirs[i].Entries[k]
			e.Ignored = ignored[e.Path] || v.under(ignored, e.Path)
			e.Change = marks[e.Path]
			if e.Change == "" && !e.Ignored { // git names only the folder when all in it is new
				for up := path.Dir(e.Path); up != "."; up = path.Dir(up) {
					if marks[up] == "new" {
						e.Change = "new"
					}
				}
			}
		}
	}
	// A folder that is all new is a change too, but can't be opened as a file.
	for i, c := range v.Changes {
		v.Changes[i].Path = strings.TrimSuffix(c.Path, "/")
	}
}

// under: what is in an ignored folder is ignored too.
func (v *View) under(ignored map[string]bool, p string) bool {
	for up := path.Dir(p); up != "."; up = path.Dir(up) {
		if ignored[up] {
			return true
		}
	}
	return false
}

// changes reads what git status said. prefix is where the folder is in its repository.
func changes(said, prefix string) []Entry {
	out := []Entry{}
	parts := strings.Split(said, "\x00")
	for i := 0; i < len(parts); i++ {
		s := parts[i]
		if len(s) < 4 {
			continue
		}
		how, p := s[:2], s[3:]
		if strings.ContainsAny(how, "RC") {
			i++ // its old name comes next
		}
		p, in := strings.CutPrefix(p, prefix)
		if !in || p == "" {
			continue
		}
		e := Entry{Path: p, Name: path.Base(p), Dir: strings.HasSuffix(p, "/"), Change: "changed", Closed: secret(strings.TrimSuffix(p, "/"))}
		switch {
		case how == "??" || strings.Contains(how, "A"):
			e.Change = "new"
		case strings.Contains(how, "D"):
			e.Change = "deleted"
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b Entry) int { return strings.Compare(a.Path, b.Path) })
	return out[:min(len(out), most)]
}
