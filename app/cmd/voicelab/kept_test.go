package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestReadMeaning(t *testing.T) {
	for in, want := range map[string]meaning{
		`{"meant":"open the pane","sure":false,"answer":"Which one?"}`:      {"open the pane", "Which one?", false},
		"```json\n{\"meant\": \"open the pane\", \"answer\": \"Ok.\"}\n```": {"open the pane", "Ok.", true},
		`{"meant":" ","sure":true,"answer":"Hm?"}`:                          {"open the pain", "Hm?", true},
		`Sorry, what?`: {"open the pain", "Sorry, what?", true},
	} {
		if got := readMeaning(in, "open the pain"); got != want {
			t.Errorf("%q: %+v", in, got)
		}
	}
}

// TestKept talks to the real Claude CLI (VOICELAB_AI=claude:haiku): once broken off, the next answer is to
// the next question.
func TestKept(t *testing.T) {
	ai := os.Getenv("VOICELAB_AI")
	if !strings.HasPrefix(ai, "claude:") {
		t.Skip("VOICELAB_AI is not a claude model")
	}
	b, stop, err := newBrain(ai)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if _, err := b.understand(context.Background(), "Hello there."); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := b.understand(ctx, "Why do people like"); err == nil {
		t.Fatal("not broken off")
	}
	at := time.Now()
	r, err := b.understand(context.Background(), "Why do people like to resize the left pain?")
	t.Logf("%v %+v %v", time.Since(at).Round(10*time.Millisecond), r, err)
	if err != nil || !strings.Contains(r.Meant, "pane") {
		t.Fatal("wrong answer")
	}
}
