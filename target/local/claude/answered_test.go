package claude

import (
	"encoding/json"
	"testing"
)

func TestIsAnswer(t *testing.T) {
	for content, want := range map[string]bool{
		`[{"type":"text","text":"Done."}]`:                        true,
		`[{"type":"thinking"},{"type":"text","text":"Done."}]`:    true,
		`[{"type":"text","text":"Now this"},{"type":"tool_use"}]`: false,
		`[{"type":"tool_use"}]`:                                   false,
		`"words"`:                                                 false,
	} {
		if isAnswer(json.RawMessage(content)) != want {
			t.Error(content)
		}
	}
}
