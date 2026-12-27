package kevasoexec

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"

	"kevaso.com/core/api/client"
)

// LocalHeader is set by a program that runs in a silo (client.InCluster): every request to the
// host endpoint needs "Kevaso-Local: 1". Kevaso's client adds it to plain requests but not to
// exec and files streams (its upgrade client drops InCluster's transport), so streams are opened
// here. NOTES-kevaso.md.
var LocalHeader bool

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
	var (
		rw  io.ReadWriteCloser
		err error
	)
	if LocalHeader {
		rw, err = localUpgrade(ctx, c, method, path, body)
	} else {
		rw, err = c.Upgrade(ctx, method, path, "kevaso-exec", body)
	}
	if err != nil {
		return nil, err
	}
	s := &Stream{rw: rw}
	context.AfterFunc(ctx, func() { _ = rw.Close() })
	return s, nil
}

var localTransport = &http.Transport{
	ForceAttemptHTTP2: false,
	TLSNextProto:      map[string]func(string, *tls.Conn) http.RoundTripper{},
}

// localUpgrade is client.Upgrade with the Kevaso-Local header, for in-silo clients.
func localUpgrade(ctx context.Context, c *client.Client, method, path string, body any) (io.ReadWriteCloser, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "kevaso-exec")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Kevaso-Local", "1")
	if c.Token != nil {
		tok, err := c.Token(ctx)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := (&http.Client{Transport: localTransport}).Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return nil, fmt.Errorf("%s %s: %s: %s", method, path, resp.Status, bytes.TrimSpace(data))
	}
	rw, ok := resp.Body.(io.ReadWriteCloser)
	if !ok {
		_ = resp.Body.Close()
		return nil, errors.New("server switched protocols but the stream isn't writable")
	}
	return rw, nil
}
