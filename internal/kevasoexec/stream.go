package kevasoexec

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"sync"

	"kevaso.com/core/api/client"
)

// Stream is one exec or files stream: stdin frames out, output frames in.
type Stream struct {
	rw io.ReadWriteCloser
	mu sync.Mutex
}

func (s *Stream) Write(p []byte) (int, error) {
	return client.FrameWriter{W: s.rw, Typ: client.FrameStdin, Mu: &s.mu}.Write(p)
}

func (s *Stream) CloseStdin() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return client.WriteFrame(s.rw, client.FrameStdinClose, nil)
}

// Wait reads output until the exit code.
func (s *Stream) Wait(stdout, stderr io.Writer) (int, error) {
	return client.ReadOutput(s.rw, stdout, stderr)
}

func (s *Stream) Close() error { return s.rw.Close() }

func openExec(ctx context.Context, c *client.Client, ns, silo string, cmd []string) (*Stream, error) {
	p, err := client.Path("Silo", ns, silo)
	if err != nil {
		return nil, err
	}
	return open(ctx, c, http.MethodPost, p+"/exec", client.ExecRequest{Command: cmd})
}

func openFiles(ctx context.Context, c *client.Client, ns, silo, op, path string) (*Stream, error) {
	p, err := client.Path("Silo", ns, silo)
	if err != nil {
		return nil, err
	}
	method := http.MethodGet
	if op == client.FileWrite {
		method = http.MethodPost
	}
	q := url.Values{"op": {op}, "path": {path}}
	return open(ctx, c, method, p+"/files?"+q.Encode(), nil)
}

func open(ctx context.Context, c *client.Client, method, path string, body any) (*Stream, error) {
	rw, err := c.Upgrade(ctx, method, path, "kevaso-exec", body)
	if err != nil {
		return nil, err
	}
	s := &Stream{rw: rw}
	context.AfterFunc(ctx, func() { _ = rw.Close() })
	return s, nil
}
