package cli

import (
	"os"
	"testing"
	"time"
)

func TestClaudeModelsForReal(t *testing.T) {
	if os.Getenv("LOCAL_MODELS") == "" {
		t.Skip("LOCAL_MODELS=1 asks the signed-in Claude Code what it can use")
	}
	for range 2 {
		at := time.Now()
		for _, m := range ClaudeModels(t.Context()) {
			t.Log(m.ID, "|", m.Name, m.Older, len(m.Efforts))
		}
		t.Log(time.Since(at))
	}
}
