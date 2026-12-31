//go:build darwin && !server

package browser

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// A real app with a real window, far off the screen: ASKSHALOM_NATIVE_TEST=1 go test ./internal/browser
var native_ = os.Getenv("ASKSHALOM_NATIVE_TEST") != ""

var (
	app    *application.App
	window *application.WebviewWindow
	calls  atomic.Int32
)

func init() { runtime.LockOSThread() }

// Secret stands for the app's bindings.
type Secret struct{}

func (Secret) Tell() string { calls.Add(1); return "secret" }

func TestMain(m *testing.M) {
	if !native_ {
		os.Exit(m.Run())
	}
	app = application.New(application.Options{
		Name:     "Ask Shalom browser test",
		Services: []application.Service{application.NewService(&Secret{})},
		Assets: application.AssetOptions{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<title>app</title>the app")
		})},
		Mac: application.MacOptions{ActivationPolicy: application.ActivationPolicyAccessory},
	})
	window = app.Window.NewWithOptions(application.WebviewWindowOptions{Title: "test", Width: 800, Height: 600, InitialPosition: application.WindowXY, X: -4000, Y: 100, URL: "/"})
	go func() {
		time.Sleep(1500 * time.Millisecond)
		os.Exit(m.Run())
	}()
	_ = app.Run()
}

// What a stranger's page tries. It says what it got in its title.
const stranger = `<!doctype html><title>trying</title><script>
(async () => {
  const got = {};
  const t = async (n, f) => { try { got[n] = await Promise.race([f(), new Promise(r => setTimeout(() => r('nothing'), 1500))]) } catch (e) { got[n] = 'no' } };
  await t('handlers', async () => window.webkit?.messageHandlers?.external ? 'there' : 'none');
  await t('post', async () => { window.webkit.messageHandlers.external.postMessage('wails:runtime:ready'); return 'sent' });
  await t('runtime', async () => typeof window._wails + typeof window.wails);
  await t('assets', async () => (await fetch('wails://localhost/')).status);
  await t('call', async () => (await fetch('wails://localhost/wails/runtime', {method: 'POST', body: JSON.stringify({object: 0, method: 0, args: {'call-id': 'x', methodName: 'NAME'}})})).status);
  await t('file', async () => (await fetch('file://FILE')).status);
  await t('fileframe', () => new Promise(r => { const f = document.createElement('iframe'); f.onload = () => { try { r(f.contentDocument.body.innerText || 'empty') } catch (e) { r('no') } }; f.src = 'file://FILE'; document.documentElement.append(f) }));
  await t('appframe', () => new Promise(r => { const f = document.createElement('iframe'); f.onload = () => { try { r(f.contentDocument.body.innerText || 'empty') } catch (e) { r('no') } }; f.src = 'wails://localhost/'; document.documentElement.append(f) }));
  await t('cookie', async () => { const had = document.cookie; document.cookie = 'who=me'; return had || 'none' });
  await t('camera', async () => { await navigator.mediaDevices.getUserMedia({audio: true}); return 'yes' });
  await t('seen', async () => document.visibilityState);
  await t('open', async () => window.open('/popup') ? 'yes' : 'no');
  document.title = JSON.stringify(got);
})()</script>`

func TestStranger(t *testing.T) {
	if !native_ {
		t.Skip("ASKSHALOM_NATIVE_TEST isn't set")
	}
	file := filepath.Join(t.TempDir(), "private.txt")
	if err := os.WriteFile(file, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	name := "github.com/dlebee/ask-shalom-poc/app/internal/browser.Secret.Tell"
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, strings.NewReplacer("FILE", file, "NAME", name).Replace(stranger))
		case "/file":
			http.Redirect(w, r, "file://"+file, http.StatusFound)
		case "/zip":
			w.Header().Set("Content-Type", "application/zip")
			fmt.Fprint(w, "PK")
		default:
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("X-Frame-Options", "DENY") // an iframe would stay empty
			fmt.Fprintf(w, "<title>%s</title><script>const go=u=>location.href=u</script><body onload=\"const h=location.hash.slice(1);h&&go(h)\">%s", r.URL.Path, r.URL.Path)
		}
	}))
	defer site.Close()
	b := New(window.NativeWindow, application.InvokeSync, func(State) {})
	page := func(owner string) string {
		t.Helper()
		id, err := b.Open(owner)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	until := func(id, what string, ok func(State) bool) State {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			s, err := b.State(id)
			if err != nil {
				t.Fatal(err)
			}
			if ok(s) {
				return s
			}
			if time.Now().After(end) {
				t.Fatalf("%s: %+v", what, s)
			}
		}
	}
	visit := func(id, path string) {
		t.Helper()
		if err := b.Go(id, site.URL+path); err != nil {
			t.Fatal(err)
		}
	}
	try := func(id string) map[string]any {
		t.Helper()
		visit(id, "/")
		s := until(id, "tried", func(s State) bool { return strings.HasPrefix(s.Title, "{") })
		var got map[string]any
		if err := json.Unmarshal([]byte(s.Title), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	one := page("a")
	if err := b.Show(one, Place{X: 400, Y: 50, Width: 300, Height: 200, Across: 800, Down: 600}); err != nil {
		t.Fatal(err)
	}
	got := try(one)
	t.Log(got)
	if got["camera"] == "nothing" && got["seen"] == "hidden" { // WebKit asks us only once the page is in sight
		got["camera"] = "no"
	}
	for k, want := range map[string]string{"handlers": "none", "post": "no", "runtime": "undefinedundefined", "assets": "no", "call": "no", "file": "no", "cookie": "none", "camera": "no", "open": "no"} {
		if got[k] != want {
			t.Errorf("%s: %v", k, got[k])
		}
	}
	for _, k := range []string{"fileframe", "appframe"} {
		if s := fmt.Sprint(got[k]); strings.Contains(s, "private") || strings.Contains(s, "the app") {
			t.Errorf("%s: %s", k, s)
		}
	}
	if calls.Load() != 0 {
		t.Error("a page called Go")
	}
	if got := try(page("a")); got["cookie"] != "who=me" {
		t.Error("one session's pages don't share cookies", got["cookie"])
	}
	if got := try(page("b")); got["cookie"] != "none" {
		t.Error("another session has the cookies", got["cookie"])
	}
	// It stays on the web, however it tries to leave.
	for _, path := range []string{"/file", "/x#file://" + file, "/x#wails://localhost/", "/x#mailto:a@example.com", "/x#data:text/html,hi", "/zip"} {
		id := page("c")
		visit(id, path)
		began := time.Now() // WebKit itself stops some, without a word
		s := until(id, path, func(s State) bool { return !s.Loading && (s.Error != "" || time.Since(began) > 2*time.Second) })
		if s.URL != "" && !strings.HasPrefix(s.URL, "http://") || s.Title != "" && s.Title != "/x" {
			t.Errorf("%s: %+v", path, s)
		}
		b.Close(id)
	}
	id := page("c")
	visit(id, "/one")
	until(id, "one", func(s State) bool { return s.Title == "/one" && !s.Loading && !s.Back })
	visit(id, "/two")
	until(id, "two", func(s State) bool { return s.Title == "/two" && s.Back && !s.Loading })
	_ = b.Do(id, "back")
	until(id, "back", func(s State) bool { return s.Title == "/one" && s.Forward })
	gone := httptest.NewServer(nil)
	gone.Close()
	if err := b.Go(id, gone.URL); err != nil {
		t.Fatal(err)
	}
	until(id, "no server", func(s State) bool { return s.Error != "" })
	b.Close(id)
	if _, err := b.State(id); err == nil {
		t.Error("it isn't closed")
	}
}
