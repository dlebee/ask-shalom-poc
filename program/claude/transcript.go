package claude

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

// transcriptJQ keeps what was said and which tools ran, one {role,text,at} per line; tool results,
// thinking, subagents and Claude Code's own notes stay out. -R with fromjson? passes over a last line
// that is still being written.
const transcriptJQ = `fromjson? | select((.type=="user" or .type=="assistant") and (.isMeta|not) and (.isSidechain|not) and (.isCompactSummary|not)) | .timestamp as $at | ((if .type=="assistant" and .message.model then {role:"model",text:.message.model} else empty end), (if .type=="assistant" and .message.usage then .message.usage | {role:"usage",text:([.input_tokens,.cache_read_input_tokens,.cache_creation_input_tokens,.output_tokens]|map(. // 0)|add|tostring)} else empty end), (.type as $t | .message.content | if type=="string" then [{type:"text",text:.}] else . end | .[]? | if .type=="text" then {role:(if $t=="user" then "you" else "agent" end),text:.text} elif .type=="tool_use" then {role:"tool",text:(.name+": "+((.input.command // .input.file_path // .input.pattern // .input.url // .input.query // .input.description // "")|tostring|.[0:400]))} else empty end)) | .+{at:$at}`

// Transcript reads the session's file: ~/.claude/projects/<folder>/<id>.jsonl. jq is one of the
// toolchains every agent has.
func (Program) Transcript(id string) []string {
	return []string{"sh", "-c", `exec jq -Rc "$1" "${CLAUDE_CONFIG_DIR:-$HOME/.claude}"/projects/*/"$2".jsonl 2>/dev/null`, "sh", transcriptJQ, id}
}

// Resumable: Claude Code only resumes a conversation that has a message.
func (Program) Resumable(id string) []string {
	return []string{"sh", "-c", `grep -q '"type":"user"' "${CLAUDE_CONFIG_DIR:-$HOME/.claude}"/projects/*/"$1".jsonl 2>/dev/null`, "sh", id}
}

// roleUsage lines carry the tokens each answer had in its context, never something said.
const roleUsage = "usage"

// ContextUse is what the last answer had in its context. Claude Code doesn't file how much fits.
func (Program) ContextUse(_ []string, transcript string) (used, max int) {
	for _, l := range strings.Split(transcript, "\n") {
		var m session.Message
		if json.Unmarshal([]byte(l), &m) == nil && m.Role == roleUsage {
			used, _ = strconv.Atoi(m.Text)
		}
	}
	return used, 0
}

// notSaid are user lines Claude Code writes itself: slash commands and their output, reminders.
var notSaid = regexp.MustCompile(`^(<(command-name|command-message|local-command-[a-z]+|system-reminder|bash-(input|stdout|stderr)|task-notification)>|Caveat: The messages below|\[Request interrupted)`)

// events are what Claude Desktop tells a session in the user's place, with what to say of each instead.
var events = map[string]string{
	"side-sessions-event": "The sessions started from here have finished their turns",
	"ci-monitor-event":    "News about a pull request",
	"scheduled-task":      "A scheduled task started",
}

var event = regexp.MustCompile(`(?s)^<([a-z-]+)(?:\s[^>]*)?>.*</([a-z-]+)>$`)

// around is what Claude Desktop puts next to the user's words: what is open beside the chat, and the marks of pasted text.
var around = regexp.MustCompile(`(?s)^<artifact-view-context[^>]*>.*?</artifact-view-context>\s*|</?pasted_content[^>]*>`)

func (Program) ParseTranscript(out string) []session.Message {
	var msgs []session.Message
	var asked time.Time // what it is answering; a note that its background work is done counts too
	for _, l := range strings.Split(out, "\n") {
		var m session.Message
		if json.Unmarshal([]byte(l), &m) != nil || m.Role == roleUsage || m.Role == roleModel {
			continue
		}
		m.Text = strings.TrimSpace(m.Text)
		if m.Role == session.RoleTool {
			m.Text = strings.TrimSuffix(m.Text, ":")
		}
		at, err := time.Parse(time.RFC3339, m.At)
		if m.Role == session.RoleYou {
			asked = at
			m.Text = strings.TrimSpace(around.ReplaceAllString(m.Text, ""))
			if e := event.FindStringSubmatch(m.Text); e != nil && e[1] == e[2] && events[e[1]] != "" {
				m.Role, m.Text = session.RoleNote, events[e[1]]
			}
		} else if err == nil && !asked.IsZero() {
			m.Took = max(0, at.Sub(asked).Milliseconds())
		}
		if m.Text == "" || m.Role == session.RoleYou && notSaid.MatchString(m.Text) {
			continue
		}
		msgs = append(msgs, m)
	}
	return msgs
}
