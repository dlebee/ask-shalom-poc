package claude

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// TestWakeForReal goes on with a Claude session of its own, in a temporary folder, that nobody has open.
func TestWakeForReal(t *testing.T) {
	if os.Getenv("LOCAL_WAKE") == "" {
		t.Skip("LOCAL_WAKE=1 starts a throwaway Claude session (haiku)")
	}
	dir := here.Real(t.TempDir())
	cmd := exec.Command("claude", "-p", "--model", "haiku", "--output-format", "json", "My code word is pomegranate. Reply only: ok")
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
	mode := os.Getenv("LOCAL_WAKE_MODE") // auto: it shouldn't ask about the files, only its own question
	if mode == "" {
		mode = "default"
	}
	file := transcript(cl.home, r.ID)
	if r.ID == "" || file == "" {
		t.Fatalf("no session: %.300s", out)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(file)) }) // that folder's only
	cl.temp, cl.desktop = nil, filepath.Join(dir, "desktop")
	at := filepath.Join(cl.desktop, "a", "b")
	if err := os.MkdirAll(at, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"sessionId": "local_1", "cliSessionId": r.ID, "title": "Throwaway wake test", "cwd": dir, "model": "haiku", "permissionMode": mode})
	if err := os.WriteFile(filepath.Join(at, "local_1.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	c := &client{c: cl}
	now := func() (s session.Session) {
		ss, err := c.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, x := range ss {
			if x.Name == "Throwaway wake test" {
				s, n = x, n+1
			}
		}
		if n != 1 {
			t.Fatalf("listed %d times", n)
		}
		return s
	}
	if s := now(); s.State != session.Asleep {
		t.Fatalf("%+v", s)
	}
	for _, x := range [][2]string{{"What is my code word? One word.", "pomegranate"}, {"With Bash, one after the other, whatever happens: touch made.txt , then in a second, separate call touch not.txt . Then ask me with AskUserQuestion: red or blue? Last, say only the colour.", "blue"}} {
		start := time.Now()
		if err := c.Send(t.Context(), "Throwaway wake test", x[0]); err != nil {
			t.Fatal(err)
		}
		if s := now(); s.State != "running" {
			t.Fatalf("%+v", s)
		}
		s := now()
		for ; (s.State == "running" || s.State == "needs-you") && time.Since(start) < 50*time.Second; s = now() {
			if s.State == "needs-you" {
				t.Log(s.Ask)
				var err error
				if strings.Contains(s.Ask, "(") {
					err = c.Send(t.Context(), s.Name, "blue")
				} else {
					err = c.Answer(t.Context(), s.Name, strings.Contains(s.Ask, "made.txt"))
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			time.Sleep(200 * time.Millisecond)
		}
		chat, _ := c.Chat(t.Context(), "Throwaway wake test")
		last := chat.Messages[len(chat.Messages)-1].Text
		t.Logf("%v: %s, note %q, answer %q", time.Since(start).Round(100*time.Millisecond), s.State, s.Note, last)
		if s.State != "idle" || !strings.Contains(strings.ToLower(last), x[1]) {
			t.Fail()
		}
	}
	// Another model from the next message, and once more while it works.
	model := func(want string) {
		t.Helper()
		if got := now().Model; got != want {
			t.Fatalf("%s, want %s", got, want)
		}
	}
	quiet := func() {
		for end := time.Now().Add(40 * time.Second); now().State != "idle" && time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		}
	}
	if err := errors.Join(c.SetModel(t.Context(), "Throwaway wake test", session.ModelPick{Model: "sonnet", Effort: "low"}), c.Send(t.Context(), "Throwaway wake test", "Say only: hello")); err != nil {
		t.Fatal(err)
	}
	quiet()
	model("claude-sonnet-5-6 (low)")
	if err := c.Send(t.Context(), "Throwaway wake test", "With Bash run: sleep 4 . Then say only: rested"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) { // in the command, or asked for it
		b, _ := os.ReadFile(file)
		if s := now(); s.State == "needs-you" || strings.Contains(string(b), `"command":"sleep 4`) {
			t.Logf("%s, %q", s.State, s.Ask)
			break
		}
	}
	if err := c.SetModel(t.Context(), "Throwaway wake test", session.ModelPick{Model: "haiku"}); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(40 * time.Second); now().State != "idle" && time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if s := now(); s.State == "needs-you" {
			_ = c.Answer(t.Context(), s.Name, true)
		}
	}
	cl.mu.Lock()
	by := cl.said(cl.paths[r.ID]).model
	cl.mu.Unlock()
	if model("claude-haiku-5-5"); !strings.HasPrefix(by, "claude-haiku") { // the very same answer, by another model
		t.Fatal(by)
	}
	// Words for it while it works: one steers it, one waits until it is done.
	say := func(send func() error) {
		t.Helper()
		if err := send(); err != nil {
			t.Fatal(err)
		}
	}
	const name = "Throwaway wake test"
	start := time.Now()
	say(func() error {
		return c.Send(t.Context(), name, "With Bash, in four separate calls, one after the other and never at once: sleep 2; echo one / sleep 2; echo two / sleep 2; echo three / sleep 2; echo four. Then say: finished.")
	})
	time.Sleep(1500 * time.Millisecond)
	say(func() error { return c.SendLater(t.Context(), name, "What is 6 times 7? Only the number.") })
	say(func() error { return c.Send(t.Context(), name, "Stop after the call you are in, and say: steered.") })
	for s := now(); s.State != "idle" && time.Since(start) < 50*time.Second; s = now() {
		if s.State == "needs-you" {
			say(func() error { return c.Answer(t.Context(), name, true) })
		}
		time.Sleep(200 * time.Millisecond)
	}
	chat, _ := c.Chat(t.Context(), name)
	var got []string
	for _, m := range chat.Messages[len(chat.Messages)-min(12, len(chat.Messages)):] {
		got = append(got, m.Role+": "+m.Text)
	}
	all := strings.ToLower(strings.Join(got, "\n"))
	t.Logf("%v\n%s", time.Since(start).Round(100*time.Millisecond), all)
	if !strings.Contains(all, "you: stop after") || strings.Contains(all, "echo four\n") && !strings.Contains(all, "steered") || !strings.HasSuffix(all, "42") || strings.Index(all, "you: what is 6") < strings.Index(all, "you: stop after") {
		t.Error("not steered, or not in order")
	}
	// One that waits is sent now after all.
	start = time.Now()
	say(func() error {
		return c.Send(t.Context(), name, "Again, in four separate calls, never at once: sleep 2; echo five / sleep 2; echo six / sleep 2; echo seven / sleep 2; echo eight. Then say: finished.")
	})
	time.Sleep(1500 * time.Millisecond)
	const sooner = "Stop after the call you are in, and say only: promoted."
	say(func() error { return c.SendLater(t.Context(), name, sooner) })
	say(func() error { return c.SendNow(t.Context(), name, sooner) })
	for s := now(); s.State != "idle" && time.Since(start) < 50*time.Second; s = now() {
		if s.State == "needs-you" {
			say(func() error { return c.Answer(t.Context(), name, true) })
		}
		time.Sleep(200 * time.Millisecond)
	}
	chat, _ = c.Chat(t.Context(), name)
	last := chat.Messages[len(chat.Messages)-1].Text
	told := 0
	for _, m := range chat.Messages {
		if m.Text == sooner {
			told++
		}
	}
	t.Logf("sooner: %q after %v, told %d times", last, time.Since(start).Round(100*time.Millisecond), told)
	if !strings.Contains(strings.ToLower(last), "promoted") || told != 1 || len(chat.Sent) != 0 {
		t.Error("not sooner")
	}
	if _, err := os.Stat(filepath.Join(dir, "made.txt")); err != nil {
		t.Error("approved, not done:", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "not.txt")); err == nil && mode != "auto" {
		t.Error("declined, but done")
	}
}
