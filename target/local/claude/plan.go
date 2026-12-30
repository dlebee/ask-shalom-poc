package claude

import (
	"strings"

	"github.com/dlebee/ask-shalom-poc/session"
)

// plan is the list of steps that Claude keeps while it works: Claude Desktop's own (update_plan), or the todo list of Claude
// Code (TodoWrite). The first is changed by number, from 1, or by going on to the next step.
type plan struct {
	steps  []string
	status []string
}

func plans(tool string) bool {
	return tool == "TodoWrite" || strings.HasSuffix(tool, "__update_plan")
}

func (p *plan) update(in map[string]any) {
	items, ok := in["items"].([]any)
	if !ok {
		items, ok = in["todos"].([]any)
	}
	if ok {
		*p = plan{}
		for _, x := range items {
			i, _ := x.(map[string]any)
			text, _ := i["content"].(string)
			status, _ := i["status"].(string)
			p.steps, p.status = append(p.steps, text), append(p.status, status)
		}
	}
	set := func(n any, status string) {
		if f, ok := n.(float64); ok && f >= 1 && int(f) <= len(p.status) {
			p.status[int(f)-1] = status
		}
	}
	done, _ := in["done"].([]any)
	for _, n := range done {
		set(n, "completed")
	}
	set(in["start"], "in_progress")
	if next, _ := in["advance"].(bool); next {
		for i, s := range p.status {
			if s == "in_progress" {
				p.status[i] = "completed"
				break
			}
		}
		for i, s := range p.status {
			if s == "pending" {
				p.status[i] = "in_progress"
				break
			}
		}
	}
}

func (p *plan) now() *session.Plan {
	if len(p.steps) == 0 {
		return nil
	}
	out := session.Plan{Total: len(p.steps)}
	for i, s := range p.status {
		switch {
		case s == "completed":
			out.Done++
		case s == "in_progress" && out.Now == "":
			out.Now = p.steps[i]
		}
	}
	return &out
}

// printed is the end of the text in a tool's result.
func printed(said any) string {
	var t string
	switch x := said.(type) {
	case string:
		t = x
	case []any:
		for _, p := range x {
			if p, ok := p.(map[string]any); ok && p["type"] == "text" {
				s, _ := p["text"].(string)
				t += s + "\n"
			}
		}
	}
	r := []rune(strings.TrimSpace(t))
	return string(r[max(0, len(r)-1500):])
}
