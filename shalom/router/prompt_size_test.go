package router

import (
	"encoding/json"
	"testing"

	"github.com/dlebee/ask-shalom-poc/shalom/tools"
)

// TestPromptSize keeps what a local model has to read before every first answer small.
func TestPromptSize(t *testing.T) {
	b, _ := json.Marshal(New(nil, tools.New(nil), nil).schema())
	t.Logf("system prompt %d characters, tools %d", len(systemPrompt), len(b))
	if n := len(systemPrompt) + len(b); n > 15000 {
		t.Errorf("%d characters", n)
	}
}
