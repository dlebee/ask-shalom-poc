package main

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

// The words come in as Codex sent them on 2026-12-28: its answer begins before the sentence is marked done.
func TestWords(t *testing.T) {
	v := &live{Calling: true, spoke: time.Unix(0, 2e8), path: filepath.Join(t.TempDir(), "x")}
	w, at := &script{v: v}, time.Unix(0, 0)
	for _, s := range [][3]string{
		{"delta", "user", " Close the"}, {"delta", "user", " left pane"}, {"delta", "assistant", " Got"}, {"done", "user", " Close the left pane"},
		{"delta", "assistant", " it."}, {"delta", "user", " No,"}, {"done", "assistant", " Got it."}, {"delta", "user", " wait"}, {"done", "user", " No, wait"},
	} {
		at = at.Add(100 * time.Millisecond)
		b, _ := json.Marshal(map[string]string{"role": s[1], "delta": s[2], "text": s[2]})
		w.take("thread/realtime/transcript/"+s[0], b, at)
	}
	if len(v.Turns) != 2 || v.Turns[0].Heard != "Close the left pane" || v.Turns[0].Answer != "Got it." || v.Turns[0].Ms != 100 || !v.Turns[0].Done ||
		v.Turns[1].Heard != "No, wait" || v.Turns[1].Answer != "" || !v.Turns[1].Done {
		b, _ := json.Marshal(v.Turns)
		t.Fatalf("%s", b)
	}
}
