package acpagent

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/dlebee/ask-shalom-poc/acp"
)

// toolLine is a tool as the app shows one: "Bash: go test ./...".
func toolLine(t acp.Tool) string {
	var in struct{ Command, Path, FilePath, Target, Pattern, Query, URL string }
	_ = json.Unmarshal(t.Input, &in)
	first := func(l ...string) string {
		for _, s := range l {
			if s = strings.Join(strings.Fields(s), " "); s != "" {
				return s
			}
		}
		return ""
	}
	title := strings.Trim(t.Title, "`")
	name := map[string]string{"execute": "Bash", "edit": "Edit", "delete": "Delete", "move": "Move", "read": "Read", "search": "Grep", "fetch": "WebFetch"}[t.Kind]
	what := map[string]string{"execute": first(in.Command, title), "search": first(in.Pattern, in.Query, title), "fetch": first(in.URL, in.Query, title)}[t.Kind]
	if what == "" {
		what = first(in.Path, in.FilePath, in.Target, title)
	}
	if name == "" {
		return first(title)
	}
	return strings.TrimSuffix(name+": "+what, ": ")
}

// question is what it asks leave for.
func question(t acp.Tool) string {
	var in struct{ Command string }
	_ = json.Unmarshal(t.Input, &in)
	what := in.Command
	if what == "" {
		what = strings.Trim(t.Title, "`")
	}
	if t.Kind == "execute" || in.Command != "" {
		what = "Bash: " + what
	}
	if t.Text != "" {
		return what + "\n" + t.Text
	}
	return what
}

// inName are the choices Cursor has in a model's name: "grok-4.7[context=256k,reasoning_effort=high,fast=true]".
var inName = regexp.MustCompile(`(?:reasoning_)?effort=([a-z-]+)`)

func modelOf(s acp.Settings) string {
	m := s.Get("model")
	if m == nil {
		return ""
	}
	name := m.Value
	for _, c := range m.Choices {
		if c.Value == m.Value && c.Name != "" {
			name = c.Name
		}
	}
	effort := ""
	if e := s.Get(effortID); e != nil {
		effort = e.Value
	} else if f := inName.FindStringSubmatch(m.Value); f != nil {
		effort = f[1]
	}
	if effort != "" {
		name += " (" + effort + ")"
	}
	return name
}

const effortID = "reasoning_effort"
