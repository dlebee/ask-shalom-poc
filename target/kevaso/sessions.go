package kevaso

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	kv1 "kevaso.com/core/api/v1"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/internal/kevasoctl"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
)

// Sessions reaches the agent's session service: HTTP over an exec relay into its silo, the
// connection kept for the next call.
func (t *Target) Sessions(ctx context.Context, ref target.AgentRef) (target.SessionClient, error) {
	silo, err := t.agentSilo(ctx, ref)
	if err != nil {
		return nil, err
	}
	return &sessions{hc: kevasoctl.NewSessionHTTP(t.c, silo.Namespace, silo.Name)}, nil
}

// agentSilo finds the agent's silo by its label (the silo is normally named after the agent).
func (t *Target) agentSilo(ctx context.Context, ref target.AgentRef) (*kv1.Silo, error) {
	var s kv1.Silo
	if err := t.c.Get(ctx, "Silo", ref.Namespace, ref.Name, &s); err == nil && s.Labels[v1.LabelAgent] == ref.Name {
		if s.Status.Phase != "Running" {
			return nil, fmt.Errorf("agent %s/%s: silo is %s", ref.Namespace, ref.Name, dash(s.Status.Phase))
		}
		return &s, nil
	}
	return nil, fmt.Errorf("agent %s/%s has no silo yet", ref.Namespace, ref.Name)
}

// ReadFile runs a small read command in the agent's silo.
func (t *Target) ReadFile(ctx context.Context, ref target.AgentRef, path string, limit int) ([]byte, error) {
	silo, err := t.agentSilo(ctx, ref)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	code, err := t.c.Exec(ctx, silo.Namespace, silo.Name, append([]string{"env", "HOME=" + kevasoctl.Home(silo)}, target.ReadCommand(path, limit)...), nil, &out, io.Discard)
	if err != nil {
		return nil, err
	}
	if err := target.ReadError(code); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// WritePicture implements target.Writer.
func (t *Target) WritePicture(ctx context.Context, ref target.AgentRef, name string, data []byte) (string, error) {
	silo, err := t.agentSilo(ctx, ref)
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	code, err := t.c.Exec(ctx, silo.Namespace, silo.Name, append([]string{"env", "HOME=" + kevasoctl.Home(silo)}, target.WriteCommand(name, len(data))...), bytes.NewReader(data), &out, io.Discard)
	if err != nil {
		return "", err
	}
	return target.Written(code, out.String())
}

type sessions struct{ hc *http.Client }

func p(route, name string) string { return strings.Replace(route, "{name}", url.PathEscape(name), 1) }

func (s *sessions) List(ctx context.Context) ([]session.Session, error) {
	var out []session.Session
	return out, kevasoctl.GetJSON(ctx, s.hc, session.RouteSessions, &out)
}

func (s *sessions) Start(ctx context.Context, req session.StartRequest) (session.Session, error) {
	return target.StartIn(s.call(ctx), req)
}

func (s *sessions) Workspaces(ctx context.Context) ([]session.Workspace, error) {
	return target.WorkspacesOf(s.call(ctx))
}

func (s *sessions) AddWorkspace(ctx context.Context, req session.WorkspaceRequest) (session.Workspace, error) {
	return target.AddWorkspaceTo(s.call(ctx), req)
}

func (s *sessions) call(ctx context.Context) target.SessionCall {
	return func(method, path string, in, out any) error {
		return kevasoctl.DoJSON(ctx, s.hc, method, path, in, out)
	}
}

func (s *sessions) Send(ctx context.Context, name, text string) error {
	return kevasoctl.DoJSON(ctx, s.hc, http.MethodPost, p(session.RouteSend, name), session.SendRequest{Text: text}, nil)
}

func (s *sessions) Output(ctx context.Context, name string, lines int) (session.Output, error) {
	var out session.Output
	path := p(session.RouteOutput, name)
	if lines > 0 {
		path += fmt.Sprintf("?lines=%d", lines)
	}
	return out, kevasoctl.GetJSON(ctx, s.hc, path, &out)
}

func (s *sessions) Chat(ctx context.Context, name string) (session.Chat, error) {
	var out session.Chat
	return out, kevasoctl.GetJSON(ctx, s.hc, p(session.RouteChat, name), &out)
}

func (s *sessions) Answer(ctx context.Context, name string, approve bool) error {
	return kevasoctl.DoJSON(ctx, s.hc, http.MethodPost, p(session.RouteAnswer, name), session.AnswerRequest{Approve: approve}, nil)
}

func (s *sessions) Stop(ctx context.Context, name string) error {
	return kevasoctl.DoJSON(ctx, s.hc, http.MethodDelete, p(session.RouteSession, name), nil, nil)
}

func (s *sessions) Models(ctx context.Context) ([]session.Model, error) {
	var out []session.Model
	return out, kevasoctl.GetJSON(ctx, s.hc, session.RouteModels, &out)
}

func (s *sessions) SetModel(ctx context.Context, name string, pick session.ModelPick) error {
	return kevasoctl.DoJSON(ctx, s.hc, http.MethodPost, p(session.RouteModel, name), pick, nil)
}

func (s *sessions) Panes(ctx context.Context) ([]session.Pane, error) {
	var out []session.Pane
	return out, kevasoctl.GetJSON(ctx, s.hc, session.RoutePanes, &out)
}

func (s *sessions) Close() error {
	s.hc.CloseIdleConnections()
	return nil
}
