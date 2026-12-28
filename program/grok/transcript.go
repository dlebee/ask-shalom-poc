package grok

import (
	"strings"

	"github.com/dlebee/ask-shalom-poc/session"
)

func (Program) Transcript(id string) []string { return []string{"grok", "export", id} }

// Resumable: a session nobody has written in yet can't be exported, but it can be resumed. Starting it
// again under its id instead shows Grok's welcome page, without the session's model.
func (Program) Resumable(id string) []string {
	return []string{"sh", "-c", `o=$(grok export "$1" 2>&1) || case $o in *"no conversation content"*) ;; *) exit 1 ;; esac`, "sh", id}
}

var heading = map[string]string{"## User": session.RoleYou, "## Tools": session.RoleTool, "## Assistant": session.RoleAgent}

// ParseTranscript reads `grok export`'s Markdown: "## User", "## Tools" (one "- Tool: what" item per
// call) and "## Assistant" sections. A message that has one of those lines itself, outside a code
// block, is split there: the export doesn't mark the difference.
func (Program) ParseTranscript(out string) []session.Message {
	var msgs []session.Message
	role, fence := "", false
	var body []string
	flush := func() {
		if t := strings.TrimSpace(strings.Join(body, "\n")); role != "" && t != "" {
			msgs = append(msgs, session.Message{Role: role, Text: t})
		}
		body = nil
	}
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimRight(l, "\r")
		if r, ok := heading[l]; ok && !fence {
			flush()
			role = r
			continue
		}
		if role == session.RoleTool {
			if t, ok := strings.CutPrefix(l, "- "); ok {
				flush()
				l = t
			}
		} else if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
		}
		body = append(body, l)
	}
	flush()
	return msgs
}
