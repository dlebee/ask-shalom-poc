package v1

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

var safeName = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)
var safeBranch = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// Dir is the repo's folder under the workspace: Path, else the last part of the URL without .git.
func (r Repo) Dir() string {
	if r.Path != "" {
		return r.Path
	}
	u, err := url.Parse(r.URL)
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(path.Base(u.Path), ".git")
}

// Validate allows only public https URLs and plain folder and branch names, so the clone command
// built from them needs no shell quoting beyond what CloneScript adds.
func (r Repo) Validate() error {
	u, err := url.Parse(r.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return fmt.Errorf("repo %q: an https URL without credentials is required", r.URL)
	}
	if strings.ContainsAny(r.URL, "'\"`$\\ \n") {
		return fmt.Errorf("repo %q: bad character in URL", r.URL)
	}
	d := r.Dir()
	if !safeName.MatchString(d) || strings.Contains(d, "..") {
		return fmt.Errorf("repo %q: bad path %q", r.URL, d)
	}
	if r.Branch != "" && (!safeBranch.MatchString(r.Branch) || strings.HasPrefix(r.Branch, "-")) {
		return fmt.Errorf("repo %q: bad branch %q", r.URL, r.Branch)
	}
	return nil
}

// CloneScript makes root, then clones each repo into it unless its folder already has a .git, for sh or bash.
func CloneScript(root string, repos []Repo) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "set -e\nmkdir -p '%s'\n", root)
	for _, r := range repos {
		if err := r.Validate(); err != nil {
			return "", err
		}
		dir := root + "/" + r.Dir()
		branch := ""
		if r.Branch != "" {
			branch = " --branch '" + r.Branch + "'"
		}
		fmt.Fprintf(&b, "[ -d '%s/.git' ] || git clone --depth 50%s '%s' '%s'\n", dir, branch, r.URL, dir)
	}
	return b.String(), nil
}
