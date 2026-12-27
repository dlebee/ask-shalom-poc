// Package kevasoexec does what Ask Shalom needs inside a silo through the Kevaso API: run a
// command, upload its binary, and open a TCP-like connection to a port on the silo's localhost
// (an exec of `controller-kevaso relay`, carrying bytes both ways).
package kevasoexec

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"kevaso.com/core/api/client"

	"github.com/dlebee/ask-shalom-poc/internal/kevasodef"
)

// Run runs a command in a silo and returns its output. A non-zero exit is an error with stderr.
func Run(ctx context.Context, c *client.Client, ns, silo string, cmd ...string) (string, error) {
	var out, errb bytes.Buffer
	st, err := openExec(ctx, c, ns, silo, cmd)
	if err != nil {
		return "", err
	}
	_ = st.CloseStdin()
	code, err := st.Wait(&out, &errb)
	_ = st.Close()
	if err != nil {
		return out.String(), err
	}
	if code != 0 {
		return out.String(), fmt.Errorf("%s: exit %d: %s", strings.Join(cmd, " "), code, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// FileSHA is the sha256 of a local file.
func FileSHA(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// RemoteSHA is the sha256 of a file in the silo, "" if there is none.
func RemoteSHA(ctx context.Context, c *client.Client, ns, silo, path string) string {
	out, err := Run(ctx, c, ns, silo, "sh", "-c", "sha256sum "+path+" 2>/dev/null || true")
	if err != nil {
		return ""
	}
	sum, _, _ := strings.Cut(strings.TrimSpace(out), " ")
	return sum
}

// Upload puts the local file at dir/name in the silo (mode 0755), unless the same one is there.
// It goes in under a new name and is renamed over the old one, so a running copy is never
// overwritten in place. Returns whether it changed anything.
func Upload(ctx context.Context, c *client.Client, ns, silo, local, dir, name string) (bool, error) {
	want, err := FileSHA(local)
	if err != nil {
		return false, err
	}
	if RemoteSHA(ctx, c, ns, silo, dir+"/"+name) == want {
		return false, nil
	}
	data, err := os.ReadFile(local)
	if err != nil {
		return false, err
	}
	if _, err := Run(ctx, c, ns, silo, "mkdir", "-p", dir); err != nil {
		return false, err
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&tar.Header{Name: "./" + name + ".new", Mode: 0o755, Size: int64(len(data)), ModTime: time.Now()}); err != nil {
		return false, err
	}
	if _, err := tw.Write(data); err != nil {
		return false, err
	}
	if err := tw.Close(); err != nil {
		return false, err
	}
	s, err := openFiles(ctx, c, ns, silo, client.FileWrite, dir)
	if err != nil {
		return false, fmt.Errorf("upload: %w", err)
	}
	go func() {
		_, _ = io.Copy(s, &buf)
		_ = s.CloseStdin()
	}()
	var errb bytes.Buffer
	code, err := s.Wait(io.Discard, &errb)
	_ = s.Close()
	if err != nil {
		return false, fmt.Errorf("upload: %w", err)
	}
	if code != 0 {
		return false, fmt.Errorf("upload: exit %d: %s", code, strings.TrimSpace(errb.String()))
	}
	if _, err := Run(ctx, c, ns, silo, "mv", "-f", dir+"/"+name+".new", dir+"/"+name); err != nil {
		return false, err
	}
	return true, nil
}

// Dial opens a connection to addr (host:port, on the silo's own network) through an exec of the
// relay in the silo. Each connection is one exec stream.
func Dial(ctx context.Context, c *client.Client, ns, silo, addr string) (net.Conn, error) {
	// The stream lives as long as the connection, not as long as the dial's context.
	s, err := openExec(context.WithoutCancel(ctx), c, ns, silo, []string{kevasodef.BinPath, "relay", addr})
	if err != nil {
		return nil, err
	}
	pr, pw := io.Pipe()
	conn := &execConn{s: s, r: pr}
	go func() {
		var errb bytes.Buffer
		code, err := s.Wait(pw, &errb)
		if err == nil && code != 0 {
			err = fmt.Errorf("relay exit %d: %s", code, strings.TrimSpace(errb.String()))
		}
		if err == nil {
			err = io.EOF
		}
		pw.CloseWithError(err)
	}()
	return conn, nil
}

type execConn struct {
	s    *Stream
	r    *io.PipeReader
	once sync.Once
}

func (c *execConn) Read(p []byte) (int, error) { return c.r.Read(p) }
func (c *execConn) Write(p []byte) (int, error) {
	// Frames are at most 64 KiB.
	n := 0
	for len(p) > 0 {
		k := min(len(p), 32<<10)
		w, err := c.s.Write(p[:k])
		n += w
		if err != nil {
			return n, err
		}
		p = p[k:]
	}
	return n, nil
}
func (c *execConn) Close() error {
	c.once.Do(func() {
		_ = c.s.CloseStdin()
		_ = c.s.Close()
		_ = c.r.Close()
	})
	return nil
}
func (c *execConn) LocalAddr() net.Addr                { return execAddr{} }
func (c *execConn) RemoteAddr() net.Addr               { return execAddr{} }
func (c *execConn) SetDeadline(t time.Time) error      { return nil }
func (c *execConn) SetReadDeadline(t time.Time) error  { return nil }
func (c *execConn) SetWriteDeadline(t time.Time) error { return nil }

type execAddr struct{}

func (execAddr) Network() string { return "kevaso-exec" }
func (execAddr) String() string  { return "kevaso-exec" }

// Relay is the silo side: copy stdin to a TCP connection to addr and the connection to stdout.
func Relay(addr string) error {
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(os.Stdout, conn)
		close(done)
	}()
	_, _ = io.Copy(conn, os.Stdin)
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.CloseWrite()
	}
	<-done
	return conn.Close()
}
