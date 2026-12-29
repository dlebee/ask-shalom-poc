package kevasoctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"kevaso.com/core/api/client"

	"github.com/dlebee/ask-shalom-poc/internal/kevasoexec"
	"github.com/dlebee/ask-shalom-poc/session"
)

// SessionBase is the URL base for a session service reached through NewSessionHTTP.
const SessionBase = "http://session"

// NewSessionHTTP is an HTTP client whose connections are exec relays into the silo, to the
// session service on its localhost. Kept-alive connections are reused, so after the first
// request a call costs one round trip through the API server, not a new exec.
func NewSessionHTTP(c *client.Client, ns, silo string) *http.Client {
	addr := fmt.Sprintf("127.0.0.1:%d", session.Port)
	return &http.Client{
		Timeout: 60 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return kevasoexec.Dial(ctx, c, ns, silo, addr)
			},
			MaxIdleConnsPerHost: 4,
			IdleConnTimeout:     90 * time.Second,
			DisableCompression:  true,
		},
	}
}

// GetJSON GETs path and decodes the answer into out.
func GetJSON(ctx context.Context, hc *http.Client, path string, out any) error {
	return DoJSON(ctx, hc, http.MethodGet, path, nil, out)
}

// DoJSON sends a JSON request and decodes a JSON answer (out may be nil).
func DoJSON(ctx context.Context, hc *http.Client, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, method, SessionBase+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var said struct{ Error string }
		if json.Unmarshal(data, &said) == nil && said.Error != "" {
			return errors.New(said.Error) // in words for people already
		}
		return fmt.Errorf("%s %s: %s: %s", method, path, resp.Status, strings.TrimSpace(string(data)))
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}
