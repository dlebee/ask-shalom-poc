package grok

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

// The export has no times. Grok files when each prompt was sent and when each turn ended: they go
// first, as one line of JSON before the first heading.
const transcriptSh = `cd "${GROK_HOME:-$HOME/.grok}" 2>/dev/null && {
  p=$(cat sessions/*/prompt_history.jsonl 2>/dev/null | jq -Rc --arg id "$1" 'fromjson? | select(.session_id==$id) | {at:.timestamp,text:.prompt}' 2>/dev/null | jq -sc . 2>/dev/null)
  e=$(jq -c '[.turns[]?.endedAt]' "agent-host/sessions/$1/usage.json" 2>/dev/null)
  printf '{"asked":%s,"ended":%s}\n' "${p:-[]}" "${e:-[]}"
  cd - >/dev/null
}
exec grok export "$1"`

func (Program) Transcript(id string) []string { return []string{"sh", "-c", transcriptSh, "sh", id} }

type times struct {
	Asked []struct{ At, Text string }
	Ended []string
}

// put gives your messages the time they were sent, and the last one of each turn the time it ended.
func (t times) put(msgs []session.Message) {
	same := func(a, b string) bool {
		return strings.Join(strings.Fields(a), " ") == strings.Join(strings.Fields(b), " ")
	}
	next, ends, from := 0, 0, time.Time{}
	for i := range msgs {
		if msgs[i].Role == session.RoleYou {
			from = time.Time{}
			for j := next; j < len(t.Asked); j++ { // some may never have got into the conversation
				if at, err := time.Parse(time.RFC3339, t.Asked[j].At); err == nil && same(t.Asked[j].Text, msgs[i].Text) {
					msgs[i].At, from, next = t.Asked[j].At, at, j+1
					break
				}
			}
		}
		if from.IsZero() || msgs[i].Role == session.RoleYou || i+1 < len(msgs) && msgs[i+1].Role != session.RoleYou {
			continue
		}
		for ; ends < len(t.Ended); ends++ { // each turn has its own end, also when you had sent more meanwhile
			if end, err := time.Parse(time.RFC3339, t.Ended[ends]); err == nil && end.After(from) {
				msgs[i].At, msgs[i].Took = t.Ended[ends], end.Sub(from).Milliseconds()
				ends++
				break
			}
		}
	}
}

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
	if first, _, _ := strings.Cut(out, "\n"); strings.HasPrefix(first, `{"asked":`) {
		var t times
		if json.Unmarshal([]byte(first), &t) == nil {
			t.put(msgs)
		}
	}
	return msgs
}
