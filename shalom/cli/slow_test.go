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

// script stands in for the CLI. $N is which call this is.
func script(t *testing.T, body string) *Model {
	d := t.TempDir()
	bin := filepath.Join(d, "cli")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho x >> "+d+"/n; N=$(wc -l < "+d+"/n | tr -d ' ')\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return &Model{Kind: Claude, Model: "haiku", Bin: bin, Workdir: d}
}

func TestSlowModel(t *testing.T) {
	h, g := hedgeAfter, giveUp
	hedgeAfter, giveUp = 300*time.Millisecond, 1500*time.Millisecond
	defer func() { hedgeAfter, giveUp = h, g }()
	const ok = `echo '{"result":"{\"reply\":\"from '$N'\"}"}'`
	ask := func(m *Model, ctx context.Context) (string, error, time.Duration) {
		t0 := time.Now()
		a, err := m.Chat(ctx, []shalom.Message{{Role: "user", Content: "hi"}}, nil)
		return a.Content, err, time.Since(t0)
	}
	if s, err, _ := ask(script(t, ok), t.Context()); s != "from 1" || err != nil {
		t.Errorf("quick: %q %v", s, err)
	}
	if s, err, d := ask(script(t, "[ $N = 1 ] && exec sleep 20\n"+ok), t.Context()); s != "from 2" || err != nil || d > 1200*time.Millisecond {
		t.Errorf("first hangs: %q %v %v", s, err, d)
	}
	if s, err, d := ask(script(t, "exec sleep 20"), t.Context()); err == nil || !strings.Contains(err.Error(), "didn't answer") || d > 2500*time.Millisecond {
		t.Errorf("both hang: %q %v %v", s, err, d)
	}
	if s, err, d := ask(script(t, "sleep 20 &\n"+ok), t.Context()); s != "from 1" && s != "from 2" || err != nil || d > 2*time.Second {
		t.Errorf("leaves a process behind: %q %v %v", s, err, d)
	}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, cancel)
	if _, err, d := ask(script(t, "exec sleep 20"), ctx); err != context.Canceled || d > 500*time.Millisecond {
		t.Errorf("stopped: %v %v", err, d)
	}
}
