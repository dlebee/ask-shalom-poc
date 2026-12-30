package claude

import (
	"bytes"
	"strings"
	"testing"
)

func TestAsideAnswer(t *testing.T) {
	for out, want := range map[string]string{
		`{"type":"result","result":" Nearly done. "}`:                      "Nearly done.|",
		`[{"type":"system"},{"type":"result","result":"Two left."}]`:       "Two left.|",
		`{"type":"result","is_error":true,"result":"Not logged in\nmore"}`: "|Claude Code stopped with an error. Not logged in",
		`oops`: "|Claude Code gave no answer",
	} {
		if a, b := asideAnswer([]byte(out)); a+"|"+b != want {
			t.Errorf("%s: %q %q", out, a, b)
		}
	}
	if a := strings.Join(asideArgs("x", "m"), " "); !strings.Contains(a, "--fork-session --no-session-persistence --tools  --strict-mcp-config --name ask-shalom-cli-") {
		t.Error(a)
	}
}

type pipe struct {
	bytes.Buffer
	closed bool
}

func (p *pipe) Close() error { p.closed = true; return nil }

// What it left running in the background keeps it open to messages after its answer.
func TestOpenForBackground(t *testing.T) {
	in := &pipe{}
	h := &host{in: in, asks: func([]ask) {}}
	h.hear([]byte(`{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"a"}]}`))
	h.hear([]byte(`{"type":"result","result":"started"}`))
	if in.closed || !h.more("and this", nil, false) {
		t.Fatal("closed too soon")
	}
	for id := range h.unread {
		h.hear([]byte(`{"type":"user","isReplay":true,"uuid":"` + id + `"}`))
	}
	h.hear([]byte(`{"type":"system","subtype":"background_tasks_changed","tasks":[]}`))
	if in.closed {
		t.Fatal("it still tells what came of it")
	}
	h.hear([]byte(`{"type":"result","result":"finished"}`))
	if !in.closed || h.more("late", nil, false) {
		t.Fatal("still open")
	}
}
