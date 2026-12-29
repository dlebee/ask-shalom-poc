package fake

import (
	"fmt"
	"strings"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
)

// Workspaces are a fake agent's, the first one left out. A clone takes CloneTime.
type Workspaces []Workspace

type Workspace struct {
	session.Workspace
	Ready time.Time `json:"ready"`
}

var CloneTime = 4 * time.Second

func (w Workspaces) List() []session.Workspace {
	out := []session.Workspace{{Name: session.DefaultWorkspace, Path: "/home/agent/work"}}
	for _, x := range w {
		if x.State == "" && time.Now().Before(x.Ready) {
			x.State = session.WorkspaceCloning
		}
		out = append(out, x.Workspace)
	}
	return out
}

// Add takes a repo with "missing" in its address for one that isn't there.
func (w *Workspaces) Add(req session.WorkspaceRequest) (session.Workspace, error) {
	x := Workspace{Workspace: session.Workspace{Name: req.Name, Repo: req.Repo}}
	if req.Repo != "" {
		r := v1.Repo{URL: req.Repo, Branch: req.Branch}
		if err := r.Validate(); err != nil {
			return x.Workspace, err
		}
		if x.Name == "" {
			x.Name = r.Dir()
		}
		if x.Ready = time.Now().Add(CloneTime); strings.Contains(req.Repo, "missing") {
			x.State, x.Message = session.WorkspaceFailed, "there is no public repository at that address"
		}
	}
	if x.Name == "" || strings.ContainsAny(x.Name, "/ ") {
		return x.Workspace, fmt.Errorf("bad workspace name %q", x.Name)
	}
	for _, o := range w.List() {
		if strings.EqualFold(o.Name, x.Name) {
			return o, fmt.Errorf("workspace exists: %s is there already", o.Name)
		}
	}
	x.Path = "/home/agent/work/" + x.Name
	*w = append(*w, x)
	l := w.List()
	return l[len(l)-1], nil
}

// Find is what a session of a workspace has as its Workspace.
func (w Workspaces) Find(name string) (string, error) {
	for i, x := range w.List() {
		switch {
		case name == "" || strings.EqualFold(x.Name, name) && i == 0:
			return "", nil
		case strings.EqualFold(x.Name, name) && x.State != "":
			return "", fmt.Errorf("workspace %s is %s", x.Name, x.State)
		case strings.EqualFold(x.Name, name):
			return x.Name, nil
		}
	}
	return "", fmt.Errorf("no such workspace: %s", name)
}
