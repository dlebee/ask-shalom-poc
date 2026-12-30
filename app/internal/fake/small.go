package fake

import (
	"context"
	"encoding/json"
	"strings"
)

// small stands in for the model of the background jobs.
type small struct{ Model }

func (m *small) JSON(_ context.Context, _, user string, schema map[string]any, out any) error {
	says := map[string]any{"status": "Docs drafted, not pushed yet", "replies": []string{"Push it", "Show me the report", "Not yet"}}
	if _, ok := schema["properties"].(map[string]any)["needs"]; ok {
		says = map[string]any{"needs": strings.HasSuffix(strings.TrimSpace(user), "?"), "what": "Answer its question"}
	}
	b, _ := json.Marshal(says)
	return json.Unmarshal(b, out)
}
