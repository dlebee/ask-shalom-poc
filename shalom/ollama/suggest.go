package ollama

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/dlebee/ask-shalom-poc/session"
)

const suggesting = `You suggest quick replies. You get the end of a conversation between USER and a coding AGENT. Write 3 messages that USER could send to AGENT next: answers or instructions, 2 to 7 words each. AGENT does the work, so USER tells it what to do, and doesn't offer to do it.
- AGENT asked for a yes: first yes, then no or not yet, then a change to it.
- AGENT gave choices: one reply for each choice, by its name.
- AGENT finished: the next steps for this work, first what AGENT said is still open.
- Something failed: ask why, try again, or a way around it that AGENT named.
Only use what the conversation says. Write in the language of USER.
status is where it stands now, in 3 to 9 words, in that language too.

Example: "AGENT: The report is ready, but the chart has no title. Should I send it to the team?"
{"status":"Report ready, waiting for your OK to send","replies":["Yes, send it","Not yet","Add a chart title first"]}
Example: "AGENT: I removed the old cache. 12 tests pass. The changes aren't committed."
{"status":"Old cache removed, not committed","replies":["Commit it","Show me the diff","Undo it"]}
Example: "USER: lies les logs\nAGENT: Je peux filtrer par date ou par niveau."
{"status":"Attend votre choix de filtre","replies":["Filtre par date","Filtre par niveau","Fais les deux"]}`

// Suggest reads the end of a session and says where it stands and what the user could answer. It only ever asks
// this machine: what sessions say stays here, wherever the other local models run.
func (m *Model) Suggest(ctx context.Context, said []session.Message) (session.Suggestion, error) {
	var out session.Suggestion
	talk := lastWords(said)
	if talk == "" {
		return out, nil
	}
	here := *m
	if here.URL = "http://127.0.0.1:11434"; Where() == "" {
		here.URL = Server()
	}
	req := map[string]any{
		"model": m.Tag, "stream": false, "think": false, "keep_alive": m.KeepAlive,
		"options":  map[string]any{"temperature": 0.2, "num_ctx": m.context(), "num_predict": 160},
		"messages": []msg{{Role: "system", Content: suggesting}, {Role: "user", Content: "<conversation>\n" + talk + "\n</conversation>"}},
		"format": map[string]any{"type": "object", "required": []string{"status", "replies"}, "properties": map[string]any{
			"status": map[string]any{"type": "string"}, "replies": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 2, "maxItems": 3}}},
	}
	var res struct{ Message msg }
	if err := here.ask(ctx, http.MethodPost, "/api/chat", req, &res); err != nil {
		return out, err
	}
	if err := json.Unmarshal([]byte(res.Message.Content), &out); err != nil {
		return session.Suggestion{}, err
	}
	return tidy(out), nil
}

// lastWords are what the user said last and what the agent answered, without what it did in between.
func lastWords(said []session.Message) string {
	var you, agent string
	for i := len(said) - 1; i >= 0 && you == ""; i-- {
		switch s := said[i]; {
		case s.Role == session.RoleAgent && agent == "":
			agent = s.Text
		case s.Role == session.RoleYou && agent == "":
			return "" // nothing answered yet
		case s.Role == session.RoleYou:
			you = s.Text
		}
	}
	if agent == "" {
		return ""
	}
	return "USER: " + end(you, 600) + "\nAGENT: " + end(agent, 3000)
}

func end(s string, most int) string {
	if r := []rune(strings.TrimSpace(s)); len(r) > most {
		return "…" + string(r[len(r)-most:])
	}
	return strings.TrimSpace(s)
}

// tidy leaves what can be shown whole and sent as it is: no commands of the agent's program, nothing twice.
func tidy(s session.Suggestion) session.Suggestion {
	out, seen := session.Suggestion{Status: strings.Join(strings.Fields(s.Status), " ")}, map[string]bool{}
	for _, r := range s.Replies {
		r = strings.TrimSpace(r)
		if r == "" || utf8.RuneCountInString(r) > 70 || strings.ContainsAny(r, "\n\r") || strings.ContainsAny(r[:1], "/!#@") || seen[strings.ToLower(r)] {
			continue
		}
		seen[strings.ToLower(r)] = true
		out.Replies = append(out.Replies, r)
	}
	return out
}
