package grok

import (
	"encoding/json"
	"regexp"
	"strings"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
)

// modelsScript prints `grok models` (what this account may use; it also refreshes the cache), then the
// cache Grok keeps of every model's settings, cut to what is needed. Seen in 2.0.25; without the cache
// the models still come, only without their choices.
const modelsScript = `grok models 2>/dev/null; echo "===="; jq -c '.models|to_entries[]|.value|{id:.name,name:.clientDisplayName,p:[.parameterDefinitions[]?|{id,v:[.parameterType.enumParameter.values[]?|{value,cost:(.increasesModelCost//false)}]}]}' "${GROK_HOME:-$HOME/.grok}/agent-host/models_cache.json" 2>/dev/null; true`

func (Program) Models() []string { return []string{"sh", "-c", modelsScript} }

var listed = regexp.MustCompile(`^\s+[-*]\s+(\S+)( \(default\))?\s*$`)

func (Program) ParseModels(out string) []session.Model {
	list, cache, _ := strings.Cut(out, "====")
	if strings.Contains(list, "not authenticated") {
		return nil // it then lists one model, "default"; the real ones come with the sign-in
	}
	known := map[string]session.Model{}
	for _, l := range strings.Split(cache, "\n") {
		var c struct {
			ID, Name string
			P        []struct {
				ID string
				V  []struct {
					Value string
					Cost  bool
				}
			}
		}
		if json.Unmarshal([]byte(l), &c) != nil {
			continue
		}
		m := session.Model{ID: c.ID, Name: c.Name}
		for _, p := range c.P {
			for _, v := range p.V {
				switch p.ID {
				case "context":
					m.Windows = append(m.Windows, session.Window{Size: v.Value, Costly: v.Cost})
				case "effort", "reasoning_effort", "reasoning":
					m.Efforts = append(m.Efforts, v.Value)
				}
			}
		}
		known[c.ID] = m
	}
	var ms []session.Model
	for _, l := range strings.Split(list, "\n") {
		x := listed.FindStringSubmatch(l)
		if x == nil {
			continue
		}
		m, ok := known[x[1]]
		if !ok {
			m = session.Model{ID: x[1]}
		}
		if m.Name == "" {
			m.Name = m.ID
		}
		m.Default = x[2] != ""
		ms = append(ms, m)
	}
	return ms
}

func (Program) Use(spec v1.ProgramSpec, p session.ModelPick) v1.ProgramSpec {
	o := v1.GrokOptions{}
	if spec.Grok != nil {
		o = *spec.Grok
	}
	o.Model, o.Effort = p.Model, p.Effort
	if p.Window != "" {
		o.Model += "[context=" + p.Window + "]"
	}
	spec.Grok = &o
	return spec
}

// Switch: "/model <model> [window] [effort]".
func (Program) Switch(p session.ModelPick) []string {
	return []string{strings.Join(strings.Fields("/model "+p.Model+" "+p.Window+" "+p.Effort), " ")}
}

var (
	switched = regexp.MustCompile(`^(Switched to |Context window set to )`)
	refused  = regexp.MustCompile(`^(?i)(Couldn't switch|unknown (context window|effort level|model)|current model does not support)`)
)

func (Program) Switched(screen []string) (string, bool) {
	lines := tail(screen, 60)
	for i := len(lines) - 1; i >= 0; i-- {
		switch l := clean(lines[i]); {
		case switched.MatchString(l):
			return l, true
		case refused.MatchString(l):
			return l, false
		}
	}
	return "", false
}

func (Program) Settings() string { return ".grok/config.toml" }

// onBox is the lower edge of the message box: "╰──── Grok 4.7 (high) · always-approve ─╯".
var onBox = regexp.MustCompile(`╰─+ ([^─╯]+?) ─╯`)

func (Program) ModelOn(screen []string, _ string) string {
	lines := tail(screen, 60)
	for i := len(lines) - 1; i >= 0; i-- {
		if m := onBox.FindStringSubmatch(lines[i]); m != nil {
			name, _, _ := strings.Cut(m[1], " · ")
			return strings.TrimSpace(name)
		}
	}
	return ""
}
