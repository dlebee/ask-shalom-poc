package openmodels

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type box map[string]string

func (b box) Get(_ context.Context, at string) (string, error) { return b[at], nil }
func (b box) Set(_ context.Context, at, key string) error {
	if key == "" {
		delete(b, at)
	} else {
		b[at] = key
	}
	return nil
}

func TestServers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Bearer right":
			http.Error(w, "no key", http.StatusUnauthorized)
		case r.URL.Path == "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"b:7b"},{"id":"a/x"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	keys := box{}
	s := &Servers{File: filepath.Join(t.TempDir(), "x", "servers.json"), Keys: keys}
	for key, want := range map[string]string{"": "wants a key", "wrong": "doesn't take that key"} {
		if _, err := s.Add(t.Context(), "Mine", srv.URL, key); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("key %q: %v", key, err)
		}
	}
	if l, _ := s.List(); len(l) != 0 || len(keys) != 0 || s.Version() != "" {
		t.Errorf("kept what failed: %v %v", l, keys)
	}
	got, err := s.Add(t.Context(), " My  server ", srv.URL+"/", "right")
	if err != nil || got.Name != "My server" || got.ID() != "at-my-server" || !slices.Equal(got.Models, []string{"a/x", "b:7b"}) {
		t.Fatalf("%+v %v", got, err)
	}
	if b, _ := os.ReadFile(s.File); strings.Contains(string(b), "right") {
		t.Error("the key is in the file")
	}
	if _, err := s.Add(t.Context(), "my-server", srv.URL+"/other", "right"); err == nil {
		t.Error("another address answered, or the name was taken twice")
	}
	if _, err := s.Add(t.Context(), "Renamed", srv.URL, "right"); err != nil {
		t.Error(err)
	}
	if l, _ := s.List(); len(l) != 1 || l[0].Name != "Renamed" || s.Version() == "" {
		t.Errorf("%+v", l)
	}
	if err := s.Remove(t.Context(), srv.URL+"/v1"); err != nil || len(keys) != 0 {
		t.Errorf("%v %v", err, keys)
	}
}

func TestAddress(t *testing.T) {
	for in, want := range map[string]string{
		"models.example.com": "https://models.example.com/v1", "https://router.example.com/v1/": "https://router.example.com/v1",
		"http://localhost:11434": "http://localhost:11434/v1", "http://127.0.0.1:1/api": "http://127.0.0.1:1/api",
		"http://spark.local:11434": "", "https://u:p@x.y": "", "https://x.y/?key=1": "", "ftp://x": "", "": "",
	} {
		if got, err := Address(in, true); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	if got, err := Address("spark.local:11434", false); got != "http://spark.local:11434/v1" || err != nil {
		t.Errorf("%q %v", got, err)
	}
}

// With the Mac's keychain: LOCAL_KEYCHAIN=1. It takes away what it put there.
func TestKeychainForReal(t *testing.T) {
	if os.Getenv("LOCAL_KEYCHAIN") == "" {
		t.Skip("LOCAL_KEYCHAIN")
	}
	const at = "https://test.invalid/v1"
	var k Keychain
	t.Cleanup(func() { _ = k.Set(context.Background(), at, "") })
	for _, key := range []string{"hf_One-2.3", "second/+="} {
		if err := k.Set(t.Context(), at, key); err != nil {
			t.Fatal(err)
		}
		if got, err := k.Get(t.Context(), at); got != key || err != nil {
			t.Errorf("%q %v", got, err)
		}
	}
	if k.Set(t.Context(), at, `a" -s "b`) == nil {
		t.Error("took quotes")
	}
	if err := k.Set(t.Context(), at, ""); err != nil {
		t.Error(err)
	}
	if got, err := k.Get(t.Context(), at); got != "" || err != nil {
		t.Errorf("still %q %v", got, err)
	}
}
