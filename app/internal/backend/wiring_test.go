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

func TestConfigsAt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	put := func(p, text string) {
		p = filepath.Join(home, p)
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	kvo := func(name string) string { return "contexts:\n  " + name + ": {server: https://x:6443}\n" }
	put("clusters/one", kvo("one")) // a file without an ending
	put("clusters/two/kvo.yaml", kvo("two"))
	put("clusters/two/key.pem", kvo("key"))
	put("clusters/two/notes.yaml", "hello: there\n")
	put("clusters/two/deep/er/kvo.yaml", kvo("deep")) // too deep, from either
	put("clusters/.hidden/kvo.yaml", kvo("hidden"))
	put("empty/readme.md", "x")
	for path, want := range map[string]string{
		"~/clusters/one": "~/clusters/one", " \"$HOME/clusters/one\" ": "~/clusters/one", "clusters/one": "~/clusters/one", home + "/clusters/one": "~/clusters/one",
		"~/clusters/two": "~/clusters/two/kvo.yaml", "~/clusters/two/": "~/clusters/two/kvo.yaml", "~/clusters": "~/clusters/one ~/clusters/two/kvo.yaml",
	} {
		fs, err := FileDiscoverer{}.At(path)
		got := ""
		for i, f := range fs {
			if i > 0 {
				got += " "
			}
			got += f.Path
		}
		if err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", path, got, err, want)
		}
	}
	for _, path := range []string{"", "~/nothing", "~/empty", "~/clusters/two/notes.yaml"} {
		if fs, err := (FileDiscoverer{}).At(path); err == nil {
			t.Errorf("%q: %+v", path, fs)
		}
	}
}
