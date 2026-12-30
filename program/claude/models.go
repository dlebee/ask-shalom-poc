package claude

import (
	"encoding/json"
	"regexp"
	"strings"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
)

// Models has Claude Code say what the owner's account can use. It has no command for that, but tells every program that
// starts it this way; no model is asked anything.
func (Program) Models() []string {
	return []string{"sh", "-c", `printf '%s\n' '{"type":"control_request","request_id":"models","request":{"subtype":"initialize"}}' | claude -p --input-format stream-json --output-format stream-json --verbose --no-session-persistence`}
}

var family = regexp.MustCompile(`[a-z]+`)

// ParseModels reads that. Without an answer it is Claude's names for the latest of each; [1m] asks for the big window.
func (Program) ParseModels(out string) []session.Model {
	both := []session.Window{{Size: "200k"}, {Size: "1m", Costly: true}}
	var all, older []session.Model
	had := map[string]bool{}
	for line := range strings.Lines(out) {
		var e struct {
			Type     string
			Response struct {
				Response struct {
					Models []struct {
						Value, ResolvedModel, DisplayName string
						Overflow                          bool
						SupportedEffortLevels             []string
					}
				}
			}
		}
		if json.Unmarshal([]byte(line), &e) != nil || e.Type != "control_response" {
			continue
		}
		for _, x := range e.Response.Response.Models {
			m := session.Model{ID: x.Value, Name: x.DisplayName, Is: x.ResolvedModel, Default: x.Value == "default", Efforts: x.SupportedEffortLevels}
			if m.ID == "" {
				continue
			}
			if m.Name == "" {
				m.Name = m.ID
			}
			if m.ID == "opus" || m.ID == "sonnet" {
				m.Windows = both
			}
			kind := family.FindString(strings.TrimPrefix(m.ID, "claude-"))
			if m.Older = x.Overflow && had[kind]; m.Older {
				older = append(older, m)
			} else {
				all = append(all, m)
			}
			had[kind] = true
		}
	}
	if len(all) > 0 {
		for i := range all {
			if all[i].Default {
				all[i].Name = "Default"
				for _, m := range all {
					if !m.Default && m.Is == all[i].Is {
						all[i].Name = "Default, " + m.Name
					}
				}
			}
		}
		return append(all, older...)
	}
	efforts := []string{"low", "medium", "high", "xhigh", "max"}
	return []session.Model{
		{ID: "default", Name: "Account default", Default: true, Efforts: efforts},
		{ID: "opus", Name: "Opus, latest", Windows: both, Efforts: efforts},
		{ID: "fable", Name: "Fable, latest", Efforts: efforts},
		{ID: "sonnet", Name: "Sonnet, latest", Windows: both, Efforts: efforts},
		{ID: "haiku", Name: "Haiku, latest", Efforts: efforts},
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
