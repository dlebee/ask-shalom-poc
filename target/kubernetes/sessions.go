package kubernetes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/httpstream"
	clientset "k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/client-go/transport/spdy"
	"k8s.io/client-go/util/exec"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
)

// Sessions opens a port-forward to the agent pod's sidecar, on a free local port, and keeps it open
// until Close: every call after that is one local HTTP round trip through the open tunnel.
func (t *Target) Sessions(ctx context.Context, ref target.AgentRef) (target.SessionClient, error) {
	// The controller names the StatefulSet after the Agent, so its one pod is <name>-0.
	pod := &corev1.Pod{}
	if err := t.client.Get(ctx, types.NamespacedName{Namespace: ref.Namespace, Name: ref.Name + "-0"}, pod); err != nil {
		return nil, fmt.Errorf("agent pod: %w", err)
	}
	if pod.Status.Phase != corev1.PodRunning {
		return nil, fmt.Errorf("agent pod is %s", pod.Status.Phase)
	}

	dialer, err := t.podDialer(pod)
	if err != nil {
		return nil, err
	}
	stop, ready := make(chan struct{}), make(chan struct{})
	fw, err := portforward.NewOnAddresses(dialer, []string{"127.0.0.1"}, []string{fmt.Sprintf("0:%d", session.Port)}, stop, ready, io.Discard, io.Discard)
	if err != nil {
		return nil, err
	}
	failed := make(chan error, 1)
	go func() { failed <- fw.ForwardPorts() }()

	select {
	case <-ready:
	case err := <-failed:
		return nil, fmt.Errorf("port-forward: %w", err)
	case <-ctx.Done():
		close(stop)
		return nil, ctx.Err()
	}
	ports, err := fw.GetPorts()
	if err != nil {
		close(stop)
		return nil, err
	}
	return &sessions{
		base: fmt.Sprintf("http://127.0.0.1:%d", ports[0].Local),
		http: &http.Client{Timeout: 30 * time.Second},
		stop: stop,
	}, nil
}

// ReadFile runs a small read command in the agent's container.
func (t *Target) ReadFile(ctx context.Context, ref target.AgentRef, path string, limit int) ([]byte, error) {
	code, out, err := t.exec(ctx, ref, target.ReadCommand(path, limit), nil)
	if err == nil {
		err = target.ReadError(code)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// WritePicture implements target.Writer.
func (t *Target) WritePicture(ctx context.Context, ref target.AgentRef, name string, data []byte) (string, error) {
	code, out, err := t.exec(ctx, ref, target.WriteCommand(name, len(data)), bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	return target.Written(code, string(out))
}

func (t *Target) exec(ctx context.Context, ref target.AgentRef, command []string, in io.Reader) (int, []byte, error) {
	cs, err := clientset.NewForConfig(t.config)
	if err != nil {
		return -1, nil, err
	}
	u := cs.CoreV1().RESTClient().Post().Resource("pods").Namespace(ref.Namespace).Name(ref.Name+"-0").SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{Container: "agent", Command: command, Stdin: in != nil, Stdout: true, Stderr: true}, scheme.ParameterCodec).URL()
	ws, err := remotecommand.NewWebSocketExecutor(t.config, http.MethodGet, u.String())
	if err != nil {
		return -1, nil, err
	}
	sp, err := remotecommand.NewSPDYExecutor(t.config, http.MethodPost, u)
	if err != nil {
		return -1, nil, err
	}
	ex, err := remotecommand.NewFallbackExecutor(ws, sp, func(err error) bool {
		return httpstream.IsUpgradeFailure(err) || httpstream.IsHTTPSProxyError(err)
	})
	if err != nil {
		return -1, nil, err
	}
	var out bytes.Buffer
	err = ex.StreamWithContext(ctx, remotecommand.StreamOptions{Stdout: &out, Stderr: io.Discard})
	var code exec.CodeExitError
	if errors.As(err, &code) {
		return code.Code, nil, nil
	}
	return 0, out.Bytes(), err
}

// podDialer dials the pod's portforward subresource over WebSocket, falling back to SPDY for API
// servers that don't take it, as kubectl does.
func (t *Target) podDialer(pod *corev1.Pod) (httpstream.Dialer, error) {
	cs, err := clientset.NewForConfig(t.config)
	if err != nil {
		return nil, err
	}
	u := cs.CoreV1().RESTClient().Post().Resource("pods").Namespace(pod.Namespace).Name(pod.Name).SubResource("portforward").URL()

	transport, upgrader, err := spdy.RoundTripperFor(t.config)
	if err != nil {
		return nil, err
	}
	spdyDialer := spdy.NewDialer(upgrader, &http.Client{Transport: transport}, http.MethodPost, u)
	wsDialer, err := portforward.NewSPDYOverWebsocketDialer(u, t.config)
	if err != nil {
		return nil, err
	}
	return portforward.NewFallbackDialer(wsDialer, spdyDialer, func(err error) bool {
		return httpstream.IsUpgradeFailure(err) || httpstream.IsHTTPSProxyError(err)
	}), nil
}

// sessions is target.SessionClient over the session service's HTTP routes.
type sessions struct {
	base string
	http *http.Client
	stop chan struct{}
}

func (s *sessions) List(ctx context.Context) ([]session.Session, error) {
	var out []session.Session
	return out, s.do(ctx, http.MethodGet, session.RouteSessions, nil, &out)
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
	return func(method, path string, in, out any) error { return s.do(ctx, method, path, in, out) }
}

func (s *sessions) Send(ctx context.Context, name, text string) error {
	return s.do(ctx, http.MethodPost, route(session.RouteSend, name), session.SendRequest{Text: text}, nil)
}

func (s *sessions) Output(ctx context.Context, name string, lines int) (session.Output, error) {
	var out session.Output
	path := route(session.RouteOutput, name) + "?lines=" + strconv.Itoa(lines)
	return out, s.do(ctx, http.MethodGet, path, nil, &out)
}

func (s *sessions) Chat(ctx context.Context, name string) (session.Chat, error) {
	var out session.Chat
	return out, s.do(ctx, http.MethodGet, route(session.RouteChat, name), nil, &out)
}

func (s *sessions) Stop(ctx context.Context, name string) error {
	return s.do(ctx, http.MethodDelete, route(session.RouteSession, name), nil, nil)
}

func (s *sessions) Answer(ctx context.Context, name string, approve bool) error {
	return s.do(ctx, http.MethodPost, route(session.RouteAnswer, name), session.AnswerRequest{Approve: approve}, nil)
}

func (s *sessions) Models(ctx context.Context) ([]session.Model, error) {
	var out []session.Model
	return out, s.do(ctx, http.MethodGet, session.RouteModels, nil, &out)
}

func (s *sessions) SetModel(ctx context.Context, name string, pick session.ModelPick) error {
	return s.do(ctx, http.MethodPost, route(session.RouteModel, name), pick, nil)
}

func (s *sessions) Panes(ctx context.Context) ([]session.Pane, error) {
	var out []session.Pane
	return out, s.do(ctx, http.MethodGet, session.RoutePanes, nil, &out)
}

func (s *sessions) Close() error {
	close(s.stop)
	return nil
}

func route(pattern, name string) string {
	return strings.Replace(pattern, "{name}", url.PathEscape(name), 1)
}

func (s *sessions) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.base+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return target.SessionError(method, path, resp.StatusCode, msg)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
