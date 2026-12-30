package backend

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/dlebee/ask-shalom-poc/session"
)

// Another model for a session, asked for in words: "use Sonnet with low effort".

var (
	effortIn   = regexp.MustCompile(` \((.+)\)$`)
	modelWords = regexp.MustCompile(`[a-z]+|\d+(\.\d+)?`)
	families   = regexp.MustCompile(`opus|sonnet|haiku|fable|mythos`)
	effortSaid = `(low|medium|high|extra high|x high|xhigh|max|maximum)`
	modelSaid  = `(?:claude )?((?:opus|sonnet|haiku|fable|mythos|grok|composer)(?: [\d.]+)?)(?: latest)?`
	modelAsk   = regexp.MustCompile(asksTo + `(?:switch|change|set|use|move|put)(?: (?:it|this session|the session|the model|its model|this session['’]s model))?(?: over)?(?: to| on)? ` + modelSaid + `(?:,?(?: with| at| and| on)? ` + effortSaid + `(?: effort)?)?` + forNow)
	effortAsk  = regexp.MustCompile(asksTo + `(?:(?:set|change|switch|turn|raise|lower|put) (?:the |its |this session['’]s )?effort(?: level)?(?: up| down)? (?:to|at) ` + effortSaid + `|(?:use|switch to|change to|go to) ` + effortSaid + ` effort)` + forNow)
)

// asksModel: which model and effort the session of the call shall use. Both empty: it asks for nothing of the kind.
func asksModel(text string) (model, effort string) {
	if m := modelAsk.FindStringSubmatch(text); m != nil {
		return strings.ToLower(m[3]), strings.ToLower(m[4])
	}
	if m := effortAsk.FindStringSubmatch(text); m != nil {
		return "", strings.ToLower(m[3] + m[4])
	}
	return "", ""
}

// choose finds what was asked for among the models a session can use. now is the one it uses, such as
// "claude-opus-5-6 (medium)"; without a model said, that one stays.
func choose(models []session.Model, now, model, effort string) (session.ModelPick, string, error) {
	level := ""
	if m := effortIn.FindStringSubmatch(now); m != nil {
		now, level = strings.TrimSuffix(now, m[0]), m[1]
	}
	byID := func(id string) int {
		return slices.IndexFunc(models, func(m session.Model) bool { return strings.EqualFold(m.ID, id) || strings.EqualFold(m.Name, id) })
	}
	pick, name, efforts := session.ModelPick{}, "", []string(nil)
	model = strings.ToLower(strings.TrimSpace(model))
	words := modelWords.FindAllString(model, -1)
	current := strings.ReplaceAll(strings.ToLower(now), "-", ".")
	said := slices.DeleteFunc(slices.Clone(words), func(w string) bool { return w == "claude" || w == "latest" })
	same := len(said) > 1 && !slices.ContainsFunc(said, func(w string) bool { return !strings.Contains(current, w) }) // the very version it has
	i := -1
	switch {
	case model != "" && !same:
		if i = byID(model); i < 0 {
			i = slices.IndexFunc(models, func(m session.Model) bool {
				is := strings.ToLower(m.ID + " " + m.Name)
				return len(said) > 0 && !slices.ContainsFunc(said, func(w string) bool { return !strings.Contains(is, w) })
			})
		}
		if i < 0 {
			var names []string
			for _, m := range models {
				names = append(names, m.Name)
			}
			return pick, "", fmt.Errorf("there is no %s to pick for it. There is: %s", model, strings.Join(names, "; "))
		}
	case now == "":
		return pick, "", errors.New("which model it uses isn't known yet. Say the model too")
	default:
		i = byID(now)
	}
	if i >= 0 {
		pick.Model, name, efforts = models[i].ID, models[i].Name, models[i].Efforts
	} else { // one that isn't in the list by its version: the efforts are those of its kind
		pick.Model, name = now, now
		for _, m := range models {
			if f := families.FindString(current); f != "" && strings.Contains(m.ID, f) {
				efforts = m.Efforts
			}
		}
	}
	effort = strings.NewReplacer("extra high", "xhigh", "x high", "xhigh", "maximum", "max").Replace(strings.ToLower(strings.TrimSpace(effort)))
	switch {
	case effort != "" && len(efforts) == 0:
		return pick, "", fmt.Errorf("%s has no effort to choose", modelAloud(name))
	case effort != "" && !slices.Contains(efforts, effort):
		return pick, "", fmt.Errorf("its effort can be %s", strings.Join(efforts, ", "))
	case effort != "":
		pick.Effort = effort
	case slices.Contains(efforts, level):
		pick.Effort = level // as before
	}
	return pick, name, nil
}

var version = regexp.MustCompile(`^claude-([a-z]+)-(\d+)(?:-(\d{1,2}))?.*$`)

// modelAloud is a model as one says it: "Opus 5.6", "the latest Opus".
func modelAloud(name string) string {
	if m := version.FindStringSubmatch(name); m != nil {
		n := strings.ToUpper(m[1][:1]) + m[1][1:] + " " + m[2]
		if m[3] != "" {
			n += "." + m[3]
		}
		return n
	}
	if n, ok := strings.CutSuffix(name, ", latest"); ok {
		return "the latest " + n
	}
	return name
}

// switchModel does it, and says what the session uses from now on.
func (b *Backend) switchModel(p PaneRef, model, effort string) (string, error) {
	var s *SessionView
	agents := b.Agents()
	for i, a := range agents {
		for j, x := range a.Sessions {
			if a.Target == p.Target && a.Namespace == p.Namespace && a.Name == p.Agent && strings.EqualFold(x.Name, p.Session) {
				s, p.Session = &agents[i].Sessions[j], x.Name
			}
		}
	}
	if s == nil {
		return "", fmt.Errorf("%s has no session %q", p.Agent, p.Session)
	}
	models, err := b.AgentModels(p)
	if err != nil {
		return "", err
	}
	pick, name, err := choose(models, s.Model, model, effort)
	if err != nil {
		return "", err
	}
	if err := b.SetSessionModel(p, pick); err != nil {
		return "", err
	}
	says := b.called(p) + " uses " + modelAloud(name)
	if pick.Effort != "" {
		says += " at " + strings.Replace(pick.Effort, "xhigh", "extra high", 1) + " effort"
	}
	return says + " from now on.", nil
}
