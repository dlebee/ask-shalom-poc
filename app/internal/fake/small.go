package fake

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
)

// small stands in for the model of the background jobs.
var count = regexp.MustCompile(`(\d+) of (\d+)`)

type small struct{ Model }

func (m *small) JSON(_ context.Context, _, user string, schema map[string]any, out any) error {
	says := map[string]any{"status": "Docs drafted, not pushed yet", "replies": []string{"Push it", "Show me the report", "Not yet"}}
	if _, ok := schema["properties"].(map[string]any)["needs"]; ok {
		says = map[string]any{"needs": strings.HasSuffix(strings.TrimSpace(user), "?"), "what": "Answer its question"}
	}
	if _, ok := schema["properties"].(map[string]any)["total"]; ok {
		says = map[string]any{"text": "Moving the orders to the new form", "done": 0, "total": 0}
		if n := count.FindStringSubmatch(user); n != nil {
			says["done"], says["total"] = json.Number(n[1]), json.Number(n[2])
		}
	}
	b, _ := json.Marshal(says)
	return json.Unmarshal(b, out)
}
