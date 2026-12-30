package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/pictures"
	prog "github.com/dlebee/ask-shalom-poc/program/claude"
	"github.com/dlebee/ask-shalom-poc/session"
)

const (
	recent   = 8 << 20 // bytes at the end of a session's file that are read: days of work make big files
	mostSaid = 400     // messages shown
)

// talk is the last conversation read, kept in memory while its file stays the same: the app asks every
// second or two for the one that is open.
type talk struct {
	mu   sync.Mutex
	path string
	size int64
	mod  time.Time
	chat session.Chat
}

// Chat is what was said lately in one session, from the file Claude keeps of it.
func (c *client) Chat(ctx context.Context, name string) (session.Chat, error) {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return session.Chat{}, err
	}
	chat, err := c.c.talk.read(transcript(c.c.home, r.id))
	if err == nil {
		c.c.mu.Lock()
		chat.Sent = c.c.onTheirWay(r.id, r.State, chat.Messages)
		c.c.mu.Unlock()
	}
	return allowed(chat, r.dir), err
}

// transcript is a session's file, "" when it has none yet.
func transcript(home, id string) string {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		dir = filepath.Join(home, ".claude")
	}
	if strings.ContainsAny(id, `/\*?[`) {
		return ""
	}
	m, _ := filepath.Glob(filepath.Join(dir, "projects", "*", id+".jsonl"))
	if len(m) == 0 {
		return ""
	}
	return m[0]
}

func (t *talk) read(path string) (session.Chat, error) {
	none := session.Chat{Available: true, Messages: []session.Message{}}
	if path == "" {
		return none, nil // nothing said yet
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	f, err := os.Open(path)
	if err != nil {
		return none, errors.New("can't read what was said in this session")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return none, errors.New("can't read what was said in this session")
	}
	if t.path == path && t.size == st.Size() && t.mod.Equal(st.ModTime()) {
		return t.chat, nil
	}
	from := max(0, st.Size()-recent)
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return none, err
	}
	in := bufio.NewReaderSize(io.LimitReader(f, st.Size()-from), 256<<10)
	if from > 0 {
		_, _ = in.ReadBytes('\n') // the rest of a line cut in two
	}
	msgs, calls, err := said(in)
	if err != nil {
		return none, err
	}
	t.path, t.size, t.mod = path, st.Size(), st.ModTime()
	t.chat = session.Chat{Available: true, Messages: msgs, Steps: calls.last, Plan: calls.plan.now(), Printed: calls.printed}
	return t.chat, nil
}

// reminder is what Claude Code adds to the owner's words.
var reminder = regexp.MustCompile(`(?s)<system-reminder[^>]*>.*?</system-reminder[^>]*>\s*`)

// spoken is what Claude Desktop puts before words from a voice call.
var spoken = regexp.MustCompile(`^Spoken on a voice call[^:\n]*:\s*`)

// passedOn is a text given through the mod, in the words Claude Code puts around it: those for what a plugin
// submits, or those for a message from another session, the one that passed it on.
var passedOn = regexp.MustCompile(`(?s)^(?:The [\w-]+ plugin sent a message:\s*|(?:Another Claude session sent a message:\s*)?<cross-session-message[^>]*>\s*)?` + `(?:` + regexp.QuoteMeta(heard) + `|` + regexp.QuoteMeta(written) + `)` +
	`(.*?)(?:\s*This is how Claude Code surfaces a prompt a plugin submits.*|\s*(?:<artifact-content-authored-by-others/>.*)?</cross-session-message>.*)?$`)

// said does what program/claude does with jq inside an agent: keeps what was said and the names of the
// tools used, and leaves out results, thinking, subagents and Claude Code's own notes. The last of the calls are the steps to show.
func said(in *bufio.Reader) ([]session.Message, *calls, error) {
	var kept []string
	calls := &calls{open: map[string]call{}}
	for {
		line, err := in.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return nil, nil, err
		}
		for _, m := range entry(line, calls) {
			b, _ := json.Marshal(m)
			kept = append(kept, string(b))
		}
		if err == io.EOF {
			break // a last line still being written didn't parse and comes next time
		}
	}
	msgs := prog.Program{}.ParseTranscript(strings.Join(kept, "\n"))
	steps := calls.steps()
	if len(calls.open) == 0 && len(msgs) > 0 && msgs[len(msgs)-1].Role != session.RoleTool {
		steps = nil
	}
	calls.last = steps
	return append([]session.Message{}, msgs[max(0, len(msgs)-mostSaid):]...), calls, nil
}

// call is a tool that was used, until its result comes.
type call struct {
	name string
	in   map[string]any
}

// calls are the tools used so far without a result yet, and those of the last answer: Claude uses several at once.
type calls struct {
	open map[string]call
	of   string // the answer
	last []string
	step map[string]string // of those in last

	plan    plan
	printed string // the end of the last result
}

func (c *calls) use(answer, id string, u call) {
	if answer != c.of || c.step == nil { // what is still open of an earlier answer was cut short
		c.open, c.of, c.last, c.step = map[string]call{}, answer, nil, map[string]string{}
	}
	c.open[id] = u
	c.last = append(c.last, id)
	c.step[id] = u.name + ": " + most(u.in)
}

func (c *calls) steps() []string {
	var out []string
	for _, id := range c.last {
		if _, open := c.open[id]; open || len(c.open) == 0 {
			out = append(out, c.step[id])
		}
	}
	return out
}

// most is used with nearly all of a long command, but not the files that are written out in it.
func most(in map[string]any) string {
	s, ok := in["command"].(string)
	if !ok {
		return used(in)
	}
	var out []string
	end := ""
	for _, l := range strings.Split(s, "\n") {
		if end != "" {
			if strings.TrimSpace(l) == end {
				end = ""
			}
			continue
		}
		if m := hereDoc.FindStringSubmatch(l); m != nil {
			end = m[1]
		}
		out = append(out, l)
	}
	r := []rune(strings.Join(out, "\n"))
	return string(r[:min(4000, len(r))])
}

var hereDoc = regexp.MustCompile(`<<-?\s*['"\\]?(\w+)`)

// entry is what one line of the file holds. calls are those before it.
func entry(line []byte, calls *calls) []session.Message {
	var l struct {
		Type      string `json:"type"`
		UUID      string `json:"uuid"`
		At        string `json:"timestamp"`
		Meta      bool   `json:"isMeta"`
		Side      bool   `json:"isSidechain"`
		Compacted bool   `json:"isCompactSummary"`
		Denial    string `json:"toolDenialKind"`
		Message   struct {
			ID      string          `json:"id"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		Attachment struct { // what the user said while it was at work
			Type   string          `json:"type"`
			Mode   string          `json:"commandMode"`
			Prompt json.RawMessage `json:"prompt"`
			Meta   bool            `json:"isMeta"`
			Origin struct {
				Kind string `json:"kind"`
			} `json:"origin"`
		} `json:"attachment"`
	}
	if json.Unmarshal(line, &l) != nil {
		return nil
	}
	midway := false
	if a := l.Attachment; l.Type == "attachment" && a.Type == "queued_command" && a.Mode == "prompt" && !a.Meta {
		l.Type, l.Message.Content = "user", a.Prompt
		midway = a.Origin.Kind != "" && a.Origin.Kind != "human" // then only what came through Ask Shalom is the user's
	}
	if l.Type != "user" && l.Type != "assistant" || l.Meta || l.Side || l.Compacted {
		return nil
	}
	type part struct {
		Type  string         `json:"type"`
		Text  string         `json:"text"`
		Name  string         `json:"name"`
		ID    string         `json:"id"`
		Of    string         `json:"tool_use_id"`
		Said  any            `json:"content"`
		Input map[string]any `json:"input"`
	}
	var parts []part
	var text string
	if json.Unmarshal(l.Message.Content, &text) == nil {
		parts = []part{{Type: "text", Text: text}}
	} else {
		_ = json.Unmarshal(l.Message.Content, &parts)
	}
	role := session.RoleYou
	if l.Type == "assistant" {
		role = session.RoleAgent
	}
	var out []session.Message
	for i, p := range parts {
		m := session.Message{ID: l.UUID + "." + strconv.Itoa(i), At: l.At}
		switch p.Type {
		case "text":
			m.Role, m.Text = role, p.Text
			if role == session.RoleYou {
				m.Text = strings.TrimSpace(reminder.ReplaceAllString(p.Text, ""))
				m.Text = spoken.ReplaceAllString(m.Text, "")
				if w := passedOn.FindStringSubmatch(m.Text); w != nil {
					m.Text = strings.TrimSpace(w[1])
				} else if midway {
					continue
				}
				m.Text = pictures.Detach(m.Text)
			}
		case "tool_use":
			m.Role, m.Text = session.RoleTool, p.Name+": "+used(p.Input)
			calls.use(l.Message.ID, p.ID, call{p.Name, p.Input})
			if plans(p.Name) {
				calls.plan.update(p.Input)
			}
		case "tool_result":
			of, ok := calls.open[p.Of]
			delete(calls.open, p.Of)
			if t := printed(p.Said); ok && t != "" && !plans(of.name) {
				calls.printed = t
			}
			if s, isText := p.Said.(string); ok && isText && l.Denial == "automode-blocked" {
				m.Role, m.Text, m.Blocked = session.RoleBlocked, "Stopped by auto mode: "+of.name+" "+used(of.in), blocked(of.name, of.in, s)
			}
		}
		if m.Text != "" {
			out = append(out, m)
		}
	}
	return out
}

// used is the one input of a tool that says best what it was used for.
func used(in map[string]any) string {
	if qs, ok := in["questions"].([]any); ok { // AskUserQuestion
		var out []string
		for _, q := range qs {
			if q, ok := q.(map[string]any); ok {
				if s, ok := q["question"].(string); ok {
					out = append(out, s)
				}
			}
		}
		return strings.Join(out, " ")
	}
	for _, k := range []string{"command", "file_path", "pattern", "url", "query", "description"} {
		if s, ok := in[k].(string); ok && s != "" {
			r := []rune(s)
			return string(r[:min(400, len(r))])
		}
	}
	return ""
}
