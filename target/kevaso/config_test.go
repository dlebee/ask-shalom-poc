package kevaso

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"kevaso.com/core/api/client"
)

// A context of credential-vault says where its proxy is, which has the sign-in.
func TestProxiedContext(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "as") // a socket's path is short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock, conf := filepath.Join(dir, "kvo.sock"), filepath.Join(dir, "v.yaml")
	write := func(more string) {
		os.WriteFile(conf, []byte("contexts:\n  dev/home:\n    proxy: {socket: "+sock+", cluster: home}\n"+more), 0o600)
	}
	write("")
	c, err := ClientFromConfig(conf, "dev/home")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.List(context.Background(), "Host", ""); client.ProxyReason(err) != client.ReasonProxyNotRunning {
		t.Errorf("nobody there: %v", err)
	}
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	asked := make(chan string, 9)
	go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.URL.Path
		w.Write([]byte(`{"items":[]}`))
	}))
	if _, err := c.List(context.Background(), "Host", ""); err != nil {
		t.Error(err)
	}
	if p := <-asked; len(p) < 14 || p[:14] != "/clusters/home" {
		t.Errorf("asked for %s", p)
	}
	write("    server: https://x:6443\n")
	if _, err := ClientFromConfig(conf, "dev/home"); err == nil {
		t.Error("a proxied context with a server of its own is taken")
	}
}
