package service

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/session"
)

// A workspace is a folder in the work folder: a git repo there, whoever cloned it (the agent's spec, this
// service, the agent itself), or a folder that was added here. What was added is noted on the agent's
// disk, next to the sessions, with how its clone went. Everything runs where the program runs: the
// Kubernetes sidecar doesn't have the disk.

//go:embed workspaces.sh
var workspacesSh string

var (
	ErrNoWorkspace     = errors.New("no such workspace")
	ErrWorkspaceExists = errors.New("workspace exists")
	ErrBadWorkspace    = errors.New("bad workspace")
)

var workspaceRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func workspaceName(s string) bool {
	return workspaceRE.MatchString(s) && !strings.Contains(s, "..") && !strings.EqualFold(s, session.DefaultWorkspace)
}

// Workspaces are DefaultWorkspace, then the others by name.
func (s *Service) Workspaces(ctx context.Context) ([]session.Workspace, error) {
	args := []string{"list", s.cfg.Workdir}
	if w := s.cfg.Spec.Workspace; w != nil {
		for _, r := range w.Repos {
			if d := r.Dir(); strings.Contains(d, "/") && r.Validate() == nil { // not directly in the work folder
				args = append(args, d)
			}
		}
	}
	rc, out, err := s.workspaceSh(ctx, args...)
	if err == nil && rc != 0 {
		err = fmt.Errorf("exit status %d", rc)
	}
	if err != nil {
		return nil, fmt.Errorf("reading the workspaces: %w", err)
	}
	return readWorkspaces(s.cfg.Workdir, out), nil
}

// readWorkspaces reads the lines of `workspaces.sh list`: folder, state, repo, message, between tabs.
func readWorkspaces(workdir, out string) []session.Workspace {
	ws := []session.Workspace{}
	taken := map[string]bool{session.DefaultWorkspace: true}
	seen := map[string]bool{}
	for _, l := range strings.Split(out, "\n") {
		f := strings.SplitN(l, "\t", 4)
		if len(f) < 4 || seen[f[0]] {
			continue
		}
		dir := f[0]
		if (v1.Repo{URL: "https://x/x", Path: dir}).Validate() != nil || strings.HasPrefix(dir, ".") {
			continue
		}
		seen[dir] = true
		name := path.Base(dir)
		if taken[strings.ToLower(name)] {
			name = strings.ReplaceAll(dir, "/", "-")
		}
		for base, n := name, 2; taken[strings.ToLower(name)]; n++ {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		taken[strings.ToLower(name)] = true
		ws = append(ws, session.Workspace{Name: name, Path: path.Join(workdir, dir), State: f[1], Repo: noCredentials(f[2]), Message: whyNot(note(f[3]))})
	}
	slices.SortFunc(ws, func(a, b session.Workspace) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return append([]session.Workspace{{Name: session.DefaultWorkspace, Path: workdir}}, ws...)
}

// whyNot puts git's words for a repo it would need a password for in the user's.
func whyNot(git string) string {
	if strings.Contains(git, "could not read Username") {
		return "there is no public repository at that address"
	}
	return git
}

// noCredentials: an agent may have cloned with a token in the address.
func noCredentials(remote string) string {
	u, err := url.Parse(remote)
	if err != nil || u.User == nil {
		return remote
	}
	u.User = nil
	return u.String()
}

// AddWorkspace makes a folder, or starts to clone a repo into one: it doesn't wait for a clone that takes
// longer than a moment. A name whose clone failed can be used again.
func (s *Service) AddWorkspace(ctx context.Context, req session.WorkspaceRequest) (session.Workspace, error) {
	var none session.Workspace
	name, repo := strings.TrimSpace(req.Name), strings.TrimSpace(req.Repo)
	if repo != "" {
		r := v1.Repo{URL: repo, Branch: req.Branch}
		if err := r.Validate(); err != nil {
			return none, fmt.Errorf("%w: %w", ErrBadWorkspace, err)
		}
		if name == "" {
			name = r.Dir()
		}
	}
	if !workspaceName(name) {
		return none, fmt.Errorf("%w: a name is 1-64 letters, digits, - _ or ., starting with a letter or digit, and not %q", ErrBadWorkspace, session.DefaultWorkspace)
	}
	if err := s.ready(ctx); err != nil {
		return none, err
	}
	s.adding.Lock()
	defer s.adding.Unlock()
	if w, err := s.workspace(ctx, name); err == nil && w.State != session.WorkspaceFailed {
		return none, fmt.Errorf("%w: %s is there already", ErrWorkspaceExists, w.Name)
	} else if err != nil && !errors.Is(err, ErrNoWorkspace) {
		return none, err
	}
	rc, out, err := s.workspaceSh(ctx, "add", s.cfg.Workdir, name, repo, req.Branch)
	if err != nil {
		return none, fmt.Errorf("adding workspace %s: %w", name, err)
	}
	if rc != 0 {
		return none, fmt.Errorf("adding workspace %s: %s", name, note(out))
	}
	return s.settled(ctx, name, 3*time.Second)
}

func (s *Service) workspace(ctx context.Context, name string) (session.Workspace, error) {
	ws, err := s.Workspaces(ctx)
	if err != nil {
		return session.Workspace{}, err
	}
	for _, w := range ws {
		if strings.EqualFold(w.Name, name) {
			return w, nil
		}
	}
	return session.Workspace{}, fmt.Errorf("%w: %s", ErrNoWorkspace, name)
}

// settled is a workspace once its clone is over, or as it is after a while.
func (s *Service) settled(ctx context.Context, name string, within time.Duration) (session.Workspace, error) {
	for until := time.Now().Add(within); ; {
		w, err := s.workspace(ctx, name)
		if err != nil || w.State != session.WorkspaceCloning || time.Now().After(until) {
			return w, err
		}
		select {
		case <-ctx.Done():
			return w, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// workFolder is where a session of a workspace starts, ready for the program; "" for DefaultWorkspace.
func (s *Service) workFolder(ctx context.Context, name string) (session.Workspace, error) {
	if name == "" || strings.EqualFold(name, session.DefaultWorkspace) {
		return session.Workspace{Path: s.cfg.Workdir}, nil
	}
	w, err := s.settled(ctx, name, 20*time.Second)
	switch {
	case err != nil:
		return w, err
	case w.State == session.WorkspaceCloning:
		return w, fmt.Errorf("workspace %s is still being cloned; try again in a moment", w.Name)
	case w.State == session.WorkspaceFailed:
		return w, fmt.Errorf("workspace %s could not be cloned: %s", w.Name, w.Message)
	}
	if p, ok := s.cfg.Program.(program.Truster); ok {
		if rc, out, err := s.runThere(ctx, p.Trust(w.Path)); err != nil || rc != 0 {
			return w, fmt.Errorf("preparing workspace %s: %s %v", w.Name, note(out), err)
		}
	}
	return w, nil
}

func (s *Service) workspaceSh(ctx context.Context, args ...string) (int, string, error) {
	return s.runThere(ctx, append([]string{"sh", "-c", workspacesSh, "sh"}, args...))
}

// inFolder runs argv in dir: a program may look for a conversation under the folder it was held in.
func inFolder(dir string, argv []string) []string {
	if dir == "" || argv == nil {
		return argv
	}
	return append([]string{"sh", "-c", `cd "$1" 2>/dev/null; shift; exec "$@"`, "sh", dir}, argv...)
}
