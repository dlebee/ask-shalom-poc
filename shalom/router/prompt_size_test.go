package router

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/dlebee/ask-shalom-poc/shalom/tools"
	"github.com/dlebee/ask-shalom-poc/target"
)

// TestPromptSize keeps what a local model has to read before every first answer small.
func TestPromptSize(t *testing.T) {
	set := tools.New(nil)
	set.Manage = func(context.Context, string, target.AgentRef, string, string, string) (string, error) { return "", nil }
	set.SetScreen = func(string) error { return nil }
	set.ShowApp = func(string, bool) (string, error) { return "", nil }
	set.SetVoice, set.Speakers = func(string, string) (string, error) { return "", nil }, []string{"heart", "bella", "nicole", "sarah", "michael", "fenrir", "puck", "emma", "george"}
	set.SetReminder = func(int) (string, error) { return "", nil }
	set.SetModel = func(context.Context, string, target.AgentRef, string, string, string) (string, error) { return "", nil }
	b, _ := json.Marshal(New(nil, set, nil).schema())
	t.Logf("system prompt %d characters, tools %d", len(systemPrompt), len(b))
	if n := len(systemPrompt) + len(b); n > 19550 {
		t.Errorf("%d characters", n)
	}
}
