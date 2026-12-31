package acpagent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/target/local/openmodels"
)

type box map[string]string

func (b box) Get(_ context.Context, at string) (string, error) { return b[at], nil }
func (b box) Set(_ context.Context, at, key string) error      { b[at] = key; return nil }

func TestOpenCodeKnowsTheServers(t *testing.T) {
	models := `{"data":[{"id":"big:20b"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(models)) }))
	s := &openmodels.Servers{File: filepath.Join(t.TempDir(), "servers.json"), Keys: box{}}
	read := func() (conf struct {
		Model       string
		Permissions []struct{ Action, Resource, Effect string }
		Providers   map[string]struct {
			Env      []string
			Settings struct{ BaseURL string }
			Models   map[string]any
		}
	}, env []string) {
		t.Helper()
		env, err := openCodeEnv(t.Context(), s)
		ok(t, err)
		text, _ := strings.CutPrefix(env[len(env)-1], "OPENCODE_CONFIG_CONTENT=")
		if strings.Contains(text, "sesame") {
			t.Error("the key is in the configuration")
		}
		ok(t, json.Unmarshal([]byte(text), &conf))
		return conf, env
	}
	t.Setenv("OPENCODE_CONFIG_CONTENT", "{}")
	conf, env := read()
	if conf.Model != "" || len(conf.Providers) != 0 || conf.Permissions[0].Action != "shell" || conf.Permissions[0].Effect != "ask" || slices.Contains(env, "OPENCODE_CONFIG_CONTENT={}") {
		t.Errorf("%+v", conf)
	}
	_, err := s.Add(t.Context(), "Mine", srv.URL, "sesame")
	ok(t, err)
	models = `{"data":[{"id":"big:20b"},{"id":"new:4b"}]}`
	conf, env = read()
	p := conf.Providers["at-mine"]
	if conf.Model != "at-mine/big:20b" || p.Settings.BaseURL != srv.URL+"/v1" || len(p.Models) != 2 || !slices.Contains(env, p.Env[0]+"=sesame") {
		t.Errorf("%+v", conf)
	}
	srv.Close() // it is away: the ones it had
	if conf, _ = read(); len(conf.Providers["at-mine"].Models) != 1 {
		t.Errorf("%+v", conf)
	}
}

// A server that was added is there without restarting the app, and what was said stays.
func TestStartsAgainForNewServers(t *testing.T) {
	c, _, _ := set(t, "")
	v := "1"
	c.p.version = func() string { return v }
	first, err := c.p.connect(t.Context())
	ok(t, err)
	if same, _ := c.p.connect(t.Context()); same != first {
		t.Error("started again for nothing")
	}
	v = "2"
	second, err := c.p.connect(t.Context())
	ok(t, err)
	if second == first {
		t.Error("it goes on with the old servers")
	}
}
