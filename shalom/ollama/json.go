package ollama

import (
	"context"
	"encoding/json"
	"net/http"
)

// JSON has it answer with an object of schema, read into out.
func (m *Model) JSON(ctx context.Context, system, user string, schema map[string]any, out any) error {
	req := map[string]any{
		"model": m.Tag, "stream": false, "think": false, "keep_alive": m.KeepAlive,
		"options":  map[string]any{"temperature": 0.2, "num_ctx": m.context(), "num_predict": 160},
		"messages": []msg{{Role: "system", Content: system}, {Role: "user", Content: user}},
		"format":   schema,
	}
	var res struct{ Message msg }
	if err := m.ask(ctx, http.MethodPost, "/api/chat", req, &res); err != nil {
		return err
	}
	return json.Unmarshal([]byte(res.Message.Content), out)
}
