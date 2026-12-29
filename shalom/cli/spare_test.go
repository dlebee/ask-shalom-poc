package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

// The stand-in logs its start, and answers what it is asked on stdin; asked without --input-format it is
// the ordinary way.
const fakeClaude = `echo start >> "$0.log"
case "$*" in *--input-format*) ;; *) cat >/dev/null; echo '{"result":"{\"reply\":\"alone\"}"}'; exit;; esac
read q || exit
case "$q" in *die*) exit 1;; *hang*) exec sleep 20;; esac
echo '{"type":"assistant"}'
case "$q" in *angry*) echo '{"type":"result","is_error":true,"result":"no"}'; exit;; esac
echo '{"type":"result","result":"{\"reply\":\"open\"}","usage":{"input_tokens":3,"output_tokens":4}}'
sleep 20`

func TestSpare(t *testing.T) {
	h, f := hedgeAfter, spareFor
	hedgeAfter = 700 * time.Millisecond
	defer func() { hedgeAfter, spareFor = h, f }()
	m := script(t, fakeClaude)
	m.spare = &spare{bin: m.Bin, model: m.Model, dir: m.Workdir}
	defer m.spare.close()
	starts := func() int {
		b, _ := os.ReadFile(filepath.Join(m.Workdir, "cli.log"))
		return strings.Count(string(b), "start")
	}
	until := func(n int) {
		t.Helper()
		for end := time.Now().Add(3 * time.Second); starts() < n; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%d starts, not %d", starts(), n)
			}
		}
	}
	ask := func(system, text string) (string, int) {
		t.Helper()
		a, err := m.Chat(t.Context(), []shalom.Message{{Role: "system", Content: system}, {Role: "system", Content: "who is there"}, {Role: "user", Content: text}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return a.Content, a.Tokens
	}
	m.Warm("be brief", nil)
	until(1)
	if s, n := ask("be brief", "hi"); s != "open" || n != 7 {
		t.Fatalf("%q %d", s, n)
	}
	until(2) // the next one is ready before it is needed
	time.Sleep(50 * time.Millisecond)
	if n := starts(); n != 2 {
		t.Fatalf("%d starts", n)
	}
	for _, bad := range []string{"die", "angry", "hang"} { // then it is asked the ordinary way
		if s, _ := ask("be brief", bad); s != "alone" {
			t.Fatalf("%s: %q", bad, s)
		}
	}
	if s, _ := ask("other instructions", "hi"); s != "open" {
		t.Fatalf("other instructions: %q", s)
	}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, cancel)
	if _, err := m.Chat(ctx, []shalom.Message{{Role: "user", Content: "hang"}}, nil); err != context.Canceled {
		t.Fatal(err)
	}

	// One that waited long is replaced, and none is left at the end.
	time.Sleep(100 * time.Millisecond)
	m.spare.close()
	spareFor = 100 * time.Millisecond
	s := &spare{bin: m.Bin, dir: m.Workdir}
	n := starts()
	s.ahead("x")
	until(n + 2)
	s.close()
	s.ahead("x")
	if s.next != nil {
		t.Fatal("started after the end")
	}
}

func TestInstructionsStay(t *testing.T) {
	a, p := render([]shalom.Message{{Role: "system", Content: "rules"}, {Role: "user", Content: "one"}, {Role: "system", Content: "\nnow A\n"}, {Role: "user", Content: "two"}}, nil)
	b, _ := render([]shalom.Message{{Role: "system", Content: "rules"}, {Role: "system", Content: "now B"}, {Role: "user", Content: "two"}}, nil)
	if a != b || p != "USER: one\nNOTE: now A\nUSER: two\nYOU:" {
		t.Fatalf("%q", p)
	}
}
