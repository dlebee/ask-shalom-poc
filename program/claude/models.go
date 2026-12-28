package claude

import (
	"encoding/json"
	"strings"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
)

// Claude Code has no command that lists models, so these are its aliases for the latest of each; [1m]
// asks for the big window. Not tried on a signed-in agent yet.
func (Program) Models() []string { return nil }

func (Program) ParseModels(string) []session.Model {
	efforts := []string{"low", "medium", "high", "xhigh", "max"}
	both := []session.Window{{Size: "200k"}, {Size: "1m", Costly: true}}
	return []session.Model{
		{ID: "default", Name: "Account default", Default: true, Efforts: efforts},
		{ID: "opus", Name: "Opus, latest", Windows: both, Efforts: efforts},
		{ID: "sonnet", Name: "Sonnet, latest", Windows: both, Efforts: efforts},
		{ID: "haiku", Name: "Haiku, latest"},
		{ID: "fable", Name: "Fable, latest", Efforts: efforts},
	}
}

func modelID(p session.ModelPick) string {
	if p.Window == "1m" {
		return p.Model + "[1m]"
	}
	return p.Model
}

func (Program) Use(spec v1.ProgramSpec, p session.ModelPick) v1.ProgramSpec {
	o := v1.ClaudeOptions{}
	if spec.Claude != nil {
		o = *spec.Claude
	}
	o.Model, o.Effort = modelID(p), p.Effort
	spec.Claude = &o
	return spec
}

func (Program) Switch(p session.ModelPick) []string {
	out := []string{"/model " + modelID(p)}
	if p.Effort != "" {
		out = append(out, "/effort "+p.Effort)
	}
	return out
}

func (Program) Switched(screen []string) (string, bool) {
	lines := tail(screen, 60)
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimLeft(clean(lines[i]), "⎿ ")
		switch {
		case strings.HasPrefix(l, "Set model to"), strings.HasPrefix(l, "Set effort level to"), strings.HasPrefix(l, "Kept model as"):
			return l, true
		case strings.Contains(l, "Unknown model"), strings.HasPrefix(l, "Model '") && strings.Contains(l, "not found"), strings.HasPrefix(l, "Invalid argument"):
			return l, false
		}
	}
	return "", false
}

func (Program) Settings() string { return ".claude/settings.json" }

const roleModel = "model"

// ModelOn is the model of the last answer.
func (Program) ModelOn(_ []string, transcript string) (name string) {
	for _, l := range strings.Split(transcript, "\n") {
		var m session.Message
		if json.Unmarshal([]byte(l), &m) == nil && m.Role == roleModel {
			name = m.Text
		}
	}
	return name
}
