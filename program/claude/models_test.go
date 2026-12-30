package claude

import (
	"strings"
	"testing"
)

func TestParseModels(t *testing.T) {
	out := `not json
{"type":"system"}
{"type":"control_response","response":{"response":{"models":[
{"value":"default","resolvedModel":"claude-opus-5-6","displayName":"Default (recommended)","supportedEffortLevels":["low","max"]},
{"value":"opus","resolvedModel":"claude-opus-5-6","displayName":"Opus 5.6","supportedEffortLevels":["low","max"]},
{"value":"claude-opus-5-5","resolvedModel":"claude-opus-5-5","displayName":"Opus 5.5","overflow":true},
{"value":"claude-mythos-5-2","resolvedModel":"claude-mythos-5-2","displayName":"Mythos 5.2","overflow":true},
{"value":"claude-mythos-5-1","resolvedModel":"claude-mythos-5-1","displayName":"","overflow":true}]}}}
`
	i := strings.Index(out, "{\"type\":\"control")
	var got []string
	for _, m := range (Program{}).ParseModels(out[:i] + strings.ReplaceAll(out[i:], "\n", "") + "\n") {
		x := m.Name
		if m.Older {
			x += " (older)"
		}
		got = append(got, x)
	}
	if s := strings.Join(got, "; "); s != "Default, Opus 5.6; Opus 5.6; Mythos 5.2; Opus 5.5 (older); claude-mythos-5-1 (older)" {
		t.Error(s)
	}
	if m := (Program{}).ParseModels(""); len(m) != 5 || !m[0].Default {
		t.Errorf("%+v", m)
	}
}
