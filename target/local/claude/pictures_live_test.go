package claude

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/pictures"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// TestPictureForReal sends a picture to a Claude session of its own that nobody has open: the model has to see it
// at once, with no tool.
func TestPictureForReal(t *testing.T) {
	if os.Getenv("LOCAL_PICTURE") == "" {
		t.Skip("LOCAL_PICTURE=1 starts a throwaway Claude session (haiku)")
	}
	dir := here.Real(t.TempDir())
	cmd := exec.Command("claude", "-p", "--model", "haiku", "--output-format", "json", "Reply only: ok")
	cmd.Dir = dir
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "CLAUDE") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		ID string `json:"session_id"`
	}
	if json.Unmarshal(out, &r) != nil {
		var all []json.RawMessage
		_ = json.Unmarshal(out, &all)
		_ = json.Unmarshal(all[len(all)-1], &r)
	}
	cl := newClaude()
	file := transcript(cl.home, r.ID)
	if r.ID == "" || file == "" {
		t.Fatalf("no session: %.300s", out)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(file)) }) // that folder's only
	cl.temp, cl.desktop, cl.mods = nil, filepath.Join(dir, "desktop"), filepath.Join(dir, "shalom", "claude")
	at := filepath.Join(cl.desktop, "a", "b")
	if err := os.MkdirAll(at, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"sessionId": "local_1", "cliSessionId": r.ID, "title": "Throwaway picture test", "cwd": dir, "model": "haiku", "permissionMode": "default"})
	if err := os.WriteFile(filepath.Join(at, "local_1.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 600, 400))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{0, 130, 40, 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(200, 100, 400, 300), image.NewUniform(color.RGBA{250, 220, 0, 255}), image.Point{}, draw.Src)
	var p bytes.Buffer
	_ = png.Encode(&p, img)
	pic, err := pictures.Save(cl.pictures(), "20261229-180000-aa.png", p.Bytes(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c := &client{c: cl}
	text := pictures.Only("Which shape is this, and which two colors? A few words.", []string{pic})
	start := time.Now()
	if err := c.Send(t.Context(), "Throwaway picture test", text); err != nil {
		t.Fatal(err)
	}
	state := ""
	for state != "idle" && time.Since(start) < 40*time.Second {
		time.Sleep(200 * time.Millisecond)
		ss, err := c.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range ss {
			if s.Name == "Throwaway picture test" {
				state = s.State
				if s.Ask != "" {
					t.Fatal("asks: ", s.Ask)
				}
			}
		}
	}
	chat, _ := c.Chat(t.Context(), "Throwaway picture test")
	last := chat.Messages[len(chat.Messages)-1]
	t.Logf("%s after %v: %q", state, time.Since(start).Round(100*time.Millisecond), last.Text)
	if s := strings.ToLower(last.Text); !strings.Contains(s, "yellow") || !strings.Contains(s, "green") {
		t.Error("it didn't see it")
	}
	yours := false
	for _, m := range chat.Messages {
		yours = yours || m.Role == session.RoleYou && m.Text == text
		if m.Role == session.RoleTool {
			t.Error("used a tool: ", m.Text)
		}
	}
	if !yours {
		t.Errorf("the chat doesn't have it as sent: %+v", chat.Messages)
	}
}
