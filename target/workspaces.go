package target

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/dlebee/ask-shalom-poc/session"
)

// ErrNoWorkspaces: the agent was set up by an Ask Shalom from before there were workspaces.
var ErrNoWorkspaces = errors.New("this agent runs an older Ask Shalom, which has no workspaces: Ask Shalom has to be installed again on its target")

// errNoRoute is a session service's answer to a route it doesn't have.
var errNoRoute = errors.New("no such route")

// SessionError is what a session service's answer that isn't 2xx means. Its own errors are in words for
// people already.
func SessionError(method, path string, status int, body []byte) error {
	var said struct{ Error string }
	if json.Unmarshal(body, &said) == nil && said.Error != "" {
		return errors.New(said.Error)
	}
	err := fmt.Errorf("%s %s: %d %s: %s", method, path, status, http.StatusText(status), strings.TrimSpace(string(body[:min(len(body), 4096)])))
	if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
		return fmt.Errorf("%w: %w", errNoRoute, err)
	}
	return err
}

// SessionCall sends in to a route of a session service and reads its answer into out.
type SessionCall func(method, path string, in, out any) error

// WorkspacesOf, AddWorkspaceTo and StartIn are the calls that an older session service doesn't know, for
// the clients that reach one over HTTP.
func WorkspacesOf(call SessionCall) ([]session.Workspace, error) {
	var out []session.Workspace
	err := call(http.MethodGet, session.RouteWorkspaces, nil, &out)
	if errors.Is(err, errNoRoute) {
		return []session.Workspace{{Name: session.DefaultWorkspace}}, nil
	}
	return out, err
}

func AddWorkspaceTo(call SessionCall, req session.WorkspaceRequest) (session.Workspace, error) {
	var out session.Workspace
	err := call(http.MethodPost, session.RouteWorkspaces, req, &out)
	if errors.Is(err, errNoRoute) {
		err = ErrNoWorkspaces
	}
	return out, err
}

func StartIn(call SessionCall, req session.StartRequest) (session.Session, error) {
	var out session.Session
	if w := req.Workspace; w != "" && !strings.EqualFold(w, session.DefaultWorkspace) {
		// An older service would start it in its one folder and say nothing.
		if err := call(http.MethodGet, session.RouteWorkspaces, nil, nil); errors.Is(err, errNoRoute) {
			return out, ErrNoWorkspaces
		}
	}
	return out, call(http.MethodPost, session.RouteSessions, req, &out)
}
