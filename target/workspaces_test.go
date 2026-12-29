package target

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dlebee/ask-shalom-poc/session"
)

// A session service from before there were workspaces has one folder, and starts nothing in another.
func TestOlderService(t *testing.T) {
	started := 0
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+session.RouteSessions, func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("POST "+session.RouteSessions, func(w http.ResponseWriter, _ *http.Request) {
		started++
		_, _ = w.Write([]byte(`{"name":"x"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	call := func(method, path string, in, out any) error {
		b, _ := json.Marshal(in)
		req, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(b))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if b, _ = io.ReadAll(resp.Body); resp.StatusCode >= 300 {
			return SessionError(method, path, resp.StatusCode, b)
		}
		return json.Unmarshal(b, out)
	}
	if ws, err := WorkspacesOf(call); err != nil || len(ws) != 1 || ws[0].Name != session.DefaultWorkspace {
		t.Errorf("%+v %v", ws, err)
	}
	if _, err := AddWorkspaceTo(call, session.WorkspaceRequest{Name: "a"}); !errors.Is(err, ErrNoWorkspaces) {
		t.Error(err)
	}
	if _, err := StartIn(call, session.StartRequest{Name: "x", Workspace: "a"}); !errors.Is(err, ErrNoWorkspaces) || started != 0 {
		t.Error(err, started)
	}
	if x, err := StartIn(call, session.StartRequest{Name: "x"}); err != nil || x.Name != "x" {
		t.Error(x, err)
	}
	if err := SessionError("GET", "/x", 404, []byte(`{"error":"no such session"}`)); err.Error() != "no such session" || errors.Is(err, errNoRoute) {
		t.Error(err)
	}
}
