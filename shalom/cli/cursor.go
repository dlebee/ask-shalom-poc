package cli

import (
	"context"
	"os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/dlebee/ask-shalom-poc/session"
)

// The Cursor CLI lists a model once per effort: grok-4.7-low, grok-4.7-low-fast, grok-4.7-medium, ...
var (
	effortID   = regexp.MustCompile(`(-(none|minimal|low|medium|high|xhigh|extra-high|max))?(-fast)?$`)
	effortName = regexp.MustCompile(` (None|Minimal|Low|Medium|Extra High|High|Max|Fast)\b`)
)

// WithEffort is a Cursor model's id at another effort, such as low or low-fast.
func WithEffort(id, effort string) string { return effortID.ReplaceAllString(id, "") + "-" + effort }

// CursorModels are the models the signed-in Cursor account offers.
func CursorModels(ctx context.Context) []session.Model {
	bin, err := Find("cursor-agent")
	if err != nil {
		return nil
	}
	out, err := exec.CommandContext(ctx, bin, "--list-models").Output()
	if err != nil {
		return nil
	}
	return parseCursorModels(string(out))
}

// parseCursorModels reads "id - Name" lines, with the efforts of a model folded into one entry whose id
// is its standard effort.
func parseCursorModels(s string) []session.Model {
	type variant struct{ id, name, effort string }
	groups := map[string][]variant{}
	var order []string
	for line := range strings.Lines(s) {
		id, name, ok := strings.Cut(strings.TrimSpace(line), " - ")
		if !ok || strings.ContainsAny(id, " :") || id == "auto" {
			continue
		}
		name = strings.Trim(name, " \u200b")
		base := effortID.ReplaceAllString(id, "")
		if groups[base] == nil {
			order = append(order, base)
		}
		groups[base] = append(groups[base], variant{id, name, strings.TrimPrefix(id[len(base):], "-")})
	}
	var models []session.Model
	for _, base := range order {
		vs := groups[base]
		// Standard: the one named without an effort, else medium, else the first.
		std := slices.IndexFunc(vs, func(v variant) bool { return !effortName.MatchString(v.name) })
		if std < 0 {
			std = max(0, slices.IndexFunc(vs, func(v variant) bool { return v.effort == "medium" }))
		}
		m := session.Model{ID: vs[std].id, Name: vs[std].name}
		if len(vs) > 1 {
			m.Name = effortName.ReplaceAllString(m.Name, "")
		}
		for _, v := range vs {
			if len(vs) > 1 && v.effort != "" {
				m.Efforts = append(m.Efforts, v.effort)
			}
		}
		models = append(models, m)
	}
	slices.SortStableFunc(models, func(a, b session.Model) int { return strings.Compare(a.Name, b.Name) })
	return models
}
