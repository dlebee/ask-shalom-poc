package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/pictures"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// TestLinkForReal sends through the link into a Claude session of its own that stays open, and asks that session
// whether it knows. LOCAL_LINK is the claude to use, 1 for the usual one.
func TestLinkForReal(t *testing.T) {
	bin := os.Getenv("LOCAL_LINK")
	if bin == "" {
		t.Skip("LOCAL_LINK=1 starts a throwaway Claude session (haiku)")
	} else if bin == "1" {
		bin = "claude"
	}
	dir := here.Real(t.TempDir())
	t.Setenv("ASK_SHALOM_DIR", filepath.Join(dir, "shalom"))
	plugin, err := filepath.Abs("link")
	if err != nil {
		t.Fatal(err)
	}
	config, asked := desktopConfig(t, dir)
	cmd := exec.Command(bin, "-p", "--mcp-config", config, "--strict-mcp-config", "--model", "haiku", "--plugin-dir", plugin, "--allowedTools", "Bash(sleep:*)", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose")
	if mode := os.Getenv("LOCAL_LINK_MODE"); mode != "" {
		cmd.Args = append(cmd.Args, "--permission-mode", mode)
	}
	cmd.Dir = dir
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "CLAUDE") && !strings.HasPrefix(e, "ASK_SHALOM_INSIDE") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stop := time.AfterFunc(110*time.Second, func() { _ = cmd.Process.Kill() })
	defer stop.Stop()
	type result struct {
		Type string `json:"type"`
		ID   string `json:"session_id"`
		Text string `json:"result"`
	}
	results := make(chan result, 9)
	go func() {
		defer close(results)
		for r := bufio.NewReader(out); ; {
			l, err := r.ReadBytes('\n')
			var e result
			if json.Unmarshal(l, &e) == nil && e.Type == "result" {
				results <- e
			}
			if err != nil {
				return
			}
		}
	}()
	typed := func(s string) result {
		fmt.Fprintf(in, `{"type":"user","message":{"role":"user","content":%q}}`+"\n", s)
		return <-results
	}
	id := typed("Fact 1: my cat is Pixel. Reply only: ok").ID
	cl := newClaude()
	cl.temp, cl.desktop = nil, filepath.Join(dir, "none")
	if f := transcript(cl.home, id); id != "" && f != "" {
		t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(f)) }) // that folder's only
	}
	c := &client{c: cl}
	rows, err := cl.list(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	name := ""
	for _, r := range rows {
		if r.id == id {
			name = r.Name
			if r.Note != "" {
				t.Errorf("note %q", r.Note)
			}
		}
	}
	if name == "" {
		t.Fatal("not listed")
	}
	start := time.Now()
	if err := c.Send(t.Context(), name, "Fact 2: my dog is Waffle. Reply only: ok"); err != nil {
		t.Fatal(err)
	}
	t.Logf("answered %q after %v", (<-results).Text, time.Since(start).Round(100*time.Millisecond))
	knows := typed("Which facts have I told you? List only the facts.").Text
	t.Logf("the open session knows: %q", knows)
	if !strings.Contains(knows, "Waffle") {
		t.Fail()
	}
	chat, err := c.Chat(t.Context(), name)
	if err != nil || len(chat.Messages) < 4 || chat.Messages[2].Text != "Fact 2: my dog is Waffle. Reply only: ok" {
		t.Errorf("%v %+v", err, chat.Messages)
	}
	if os.Getenv("LOCAL_LINK_MODE") == "auto" { // a plugin can only give it the path, so it opens the file
		img := image.NewRGBA(image.Rect(0, 0, 300, 200))
		draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{250, 220, 0, 255}), image.Point{}, draw.Src)
		var p bytes.Buffer
		_ = png.Encode(&p, img)
		at, err := pictures.Save(cl.pictures(), "20261229-180000-aa.png", p.Bytes(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if err := c.Send(t.Context(), name, pictures.Only("Which color is this? One word.", []string{at})); err != nil {
			t.Fatal(err)
		}
		got := (<-results).Text
		t.Logf("picture: %q after %v", got, time.Since(start).Round(100*time.Millisecond))
		if !strings.Contains(strings.ToLower(got), "yellow") {
			t.Error("it didn't see the picture")
		}
	}
	// Words for it while it works: one steers it, one waits until it is done.
	fmt.Fprintf(in, `{"type":"user","message":{"role":"user","content":%q}}`+"\n", "Use Bash in four separate calls, one after the other and never at once: sleep 2 / sleep 2 / sleep 2 / sleep 2. Then say: finished.")
	time.Sleep(2500 * time.Millisecond)
	if err := errors.Join(c.SendLater(t.Context(), name, "What is 6 times 7? Only the number."), c.Send(t.Context(), name, "Stop after the call you are in, and say: steered.")); err != nil {
		t.Fatal(err)
	}
	first, second := (<-results).Text, (<-results).Text
	t.Logf("steered: %q, later: %q", first, second)
	if !strings.Contains(strings.ToLower(first), "steered") || !strings.Contains(second, "42") {
		t.Error("not steered, or not in order")
	}
	if chat, _ := c.Chat(t.Context(), name); !slices.ContainsFunc(chat.Messages, func(m session.Message) bool {
		return m.Role == session.RoleYou && strings.HasPrefix(m.Text, "Stop after the call")
	}) {
		t.Errorf("not shown: %+v", chat.Messages)
	}
	// One that waits is sent now after all: read during the work, so there is one result for both.
	fmt.Fprintf(in, `{"type":"user","message":{"role":"user","content":%q}}`+"\n", "Again use Bash in four separate calls, never at once: sleep 2 / sleep 2 / sleep 2 / sleep 2. Then say: finished.")
	time.Sleep(2500 * time.Millisecond)
	const sooner = "Stop after the call you are in, and say only: promoted."
	if err := c.SendLater(t.Context(), name, sooner); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1200 * time.Millisecond) // the link has seen it, and left it there
	if chat, _ := c.Chat(t.Context(), name); len(chat.Sent) != 1 || !chat.Sent[0].Later {
		t.Errorf("%+v", chat.Sent)
	}
	if err := c.SendNow(t.Context(), name, sooner); err != nil {
		t.Fatal(err)
	}
	if got := (<-results).Text; !strings.Contains(strings.ToLower(got), "promoted") {
		t.Errorf("not sooner: %q", got)
	}
	// Claude Desktop's tools, here a stand-in for them.
	if err := os.MkdirAll(filepath.Join(cl.desktop, "o", "u"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cl.desktop, "o", "u", "local_me.json"), fmt.Appendf(nil, `{"sessionId":"local_me","cliSessionId":%q,"title":"Me","cwd":%q}`, id, dir), 0o600); err != nil {
		t.Fatal(err)
	}
	cl.at = time.Time{}
	if taken, err := cl.request(t.Context(), filepath.Join(cl.mods, id+".in"), renames, []byte(`{"session":"local_other","title":"Blue header"}`), answers, nil); !taken || err != nil {
		t.Error(taken, err)
	}
	if err := cl.archive(t.Context(), "local_other", true); err != nil {
		t.Error(err)
	}
	if err := cl.archive(t.Context(), "local_other", false); err == nil || !strings.Contains(err.Error(), "It is not archived") {
		t.Error(err)
	}
	b, _ := os.ReadFile(asked)
	if string(b) != `["set_session_title", "local_other", "Blue header"]`+"\n"+`["archive_session", "local_other"]`+"\n"+`["unarchive_session", "local_other"]`+"\n" {
		t.Errorf("asked %q", b)
	}
	_ = in.Close()
	_ = cmd.Wait()
	if _, err := os.Stat(filepath.Join(cl.mods, id+".json")); err == nil {
		t.Error("still says it takes messages")
	}
}
