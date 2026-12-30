package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
)

// A session waits on another one when it stopped, that one is at work, and either Claude Desktop is to wake it once
// that is done, or it wrote to that one, had no answer yet, and says that it waits. That it started the other one
// is not enough: most of those are tasks of their own.

const talkTail = 512 << 10 // bytes at the end of a conversation looked through for that

// asked is who a session wrote to without an answer since, by Claude Desktop's id, for as long as its file stays the same.
type askedOthers struct {
	mod  time.Time
	size int64
	open map[string]bool // true: it asked to be told when that one stops
	says bool            // its last words say that it waits
}

var waitWords = regexp.MustCompile(`(?i)\b(not |no longer |n't )?(?:waiting|waits?) (?:on|for) (\S+)|\b(?:once|when|until) (?:it|that|they|the \w+ session) (?:is |are |has |have )?(?:done|finish\w*|repl\w+|answers?|reports?)\b`)

// saysWaits: for something else than the user.
func saysWaits(text string) bool {
	for _, m := range waitWords.FindAllStringSubmatch(text, -1) {
		if m[1] == "" && !strings.HasPrefix(strings.ToLower(m[2]), "you") {
			return true
		}
	}
	return false
}

func (c *claude) others(path string) askedOthers {
	st, err := os.Stat(path)
	if path == "" || err != nil {
		return askedOthers{}
	}
	if had, ok := c.wrote[path]; ok && had.mod.Equal(st.ModTime()) && had.size == st.Size() {
		return had
	}
	out := askedOthers{mod: st.ModTime(), size: st.Size()}
	if f, err := os.Open(path); err == nil {
		from := max(0, st.Size()-talkTail)
		in := bufio.NewReaderSize(io.NewSectionReader(f, from, talkTail), 256<<10)
		if from > 0 {
			_, _ = in.ReadBytes('\n')
		}
		out.open, out.says = unanswered(in)
		_ = f.Close()
	}
	if c.wrote == nil {
		c.wrote = map[string]askedOthers{}
	}
	c.wrote[path] = out
	return out
}

func unanswered(in *bufio.Reader) (open map[string]bool, says bool) {
	open = map[string]bool{}
	for {
		line, err := in.ReadBytes('\n')
		var l struct {
			Type    string `json:"type"`
			Side    bool   `json:"isSidechain"`
			Origin  *struct{ Kind, From string }
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &l) == nil && !l.Side {
			switch {
			case l.Type == "user" && l.Origin != nil:
				if l.Origin.Kind == "human" || l.Origin.Kind == "plugin" { // the user has it do something else now
					clear(open)
				}
				for id := range open { // that one wrote back, or Claude Desktop tells what became of it
					if l.Origin.From == id || bytes.Contains(line, []byte(id)) {
						delete(open, id)
					}
				}
			case l.Type == "assistant":
				var parts []struct {
					Type  string `json:"type"`
					Text  string `json:"text"`
					Name  string `json:"name"`
					Input struct {
						To     string `json:"to"`
						ID     string `json:"session_id"`
						Notify bool   `json:"notify_when_idle"`
					} `json:"input"`
				}
				_ = json.Unmarshal(l.Message.Content, &parts)
				for _, p := range parts {
					switch {
					case p.Type == "text" && strings.TrimSpace(p.Text) != "":
						says = saysWaits(p.Text)
					case p.Type == "tool_use" && (p.Name == "SendMessage" || p.Name == "mcp__ccd_session_mgmt__send_message"):
						if to := p.Input.To + p.Input.ID; strings.HasPrefix(to, "local_") {
							open[to] = p.Input.Notify
						}
					}
				}
			}
		}
		if err != nil {
			return open, says
		}
	}
}

// waitsOn sets it for all. One that needs the user waits for the user, not for them.
func (c *claude) waitsOn(rows []row, recs map[string]record) {
	for i := range rows {
		up := &rows[i]
		if up.host == "" || up.Waiting != "" || up.State != string(v1.SessionIdle) && up.State != session.Asleep {
			continue
		}
		wrote := c.others(c.paths[up.id])
		says := wrote.says || saysWaits(recs[up.id].Last.Detail)
		for _, r := range rows {
			if r.id == up.id || r.host == "" && recs[r.id].ID == "" || r.State != string(v1.SessionRunning) && r.State != string(v1.SessionNeedsYou) {
				continue
			}
			notify, open := wrote.open[r.host]
			if recs[r.id].wakes() == up.host || open && (notify || says) {
				up.WaitsOn = append(up.WaitsOn, r.Name)
			}
		}
	}
}
