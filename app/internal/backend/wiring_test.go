package backend

import (
	"os"
	"path/filepath"
	"testing"
)

// The two config formats the app reads: kvo's (contexts is a map) and a kubeconfig (a list).
func TestReadConfigFiles(t *testing.T) {
	dir := t.TempDir()
	kvo := filepath.Join(dir, "kvo.yaml")
	os.WriteFile(kvo, []byte("current-context: b\ncontexts:\n  b: {server: https://x:6443, ca: ca.pem}\n  a: {server: https://y:6443, ca: ca.pem, login: true}\n"), 0o600)
	kube := filepath.Join(dir, "kubeconfig")
	os.WriteFile(kube, []byte("apiVersion: v1\nkind: Config\ncontexts:\n- name: kind-x\n  context: {cluster: x}\n"), 0o600)
	f, err := FileDiscoverer{}.Read(kvo)
	if err != nil || f.Platform != "kevaso" || len(f.Contexts) != 2 || f.Contexts[0] != "a" {
		t.Fatalf("kvo: %+v %v", f, err)
	}
	f, err = FileDiscoverer{}.Read(kube)
	if err != nil || f.Platform != "kubernetes" || len(f.Contexts) != 1 || f.Contexts[0] != "kind-x" {
		t.Fatalf("kube: %+v %v", f, err)
	}
}
