package local

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
)

// keepFor: a record not written for this long is left alone. There can be hundreds, 150 KB each.
const keepFor = 14 * 24 * time.Hour

// record is what Claude Desktop keeps about a session, only the fields that say what it is and where it came
// from. The format isn't documented: whatever can't be read is as if it weren't there.
type record struct {
	ID       string `json:"sessionId"`
	Claude   string `json:"cliSessionId"`
	Title    string `json:"title"`
	CWD      string `json:"cwd"`
	Archived bool   `json:"isArchived"`
	ActiveAt int64  `json:"lastActivityAt"` // ms
	Model    string `json:"model"`
	Effort   string `json:"effort"`
	Mode     string `json:"permissionMode"`
	Allowed  []struct {
		Type string   `json:"type"`
		Dirs []string `json:"directories"`
	} `json:"sessionPermissionUpdates"` // what the user allowed in it so far
	Fork string `json:"forkedFromSessionId"`
	Last struct {
		Category string `json:"status_category"`
		Needs    string `json:"needs_action"`
		Message  string `json:"summarizes_uuid"`
	} `json:"postTurnSummary"` // how its last turn ended
	Spawned struct {
		From string `json:"sessionId"`
		Side bool   `json:"btw"`        // a side chat
		User any    `json:"userFork"`   // true: the user made it, not that session
		Wake any    `json:"wakeParent"` // false: that session isn't told when this one is done
	} `json:"spawnedFrom"`
}

func (r record) from() string {
	if r.Fork != "" {
		return r.Fork
	}
	return r.Spawned.From
}

// awaited is the session that is told when this one is done, by Claude Desktop's id; empty: none.
func (r record) awaited() string {
	if s := r.Spawned; !s.Side && s.User != true && s.Wake != false {
		return s.From
	}
	return ""
}

// waitsOn sets which sessions stopped for others that they started: Claude Desktop has them go on once those are
// done. One that needs the user waits for the user, not for them.
func waitsOn(rows []row, recs map[string]record) {
	at := map[string]*row{}
	for i := range rows {
		if h := rows[i].host; h != "" {
			at[h] = &rows[i]
		}
	}
	for i := range rows {
		r := &rows[i]
		if r.State != string(v1.SessionRunning) && r.State != string(v1.SessionNeedsYou) {
			continue
		}
		up := at[recs[r.id].awaited()]
		if up != nil && up != r && up.Waiting == "" && (up.State == string(v1.SessionIdle) || up.State == session.Asleep) {
			up.WaitsOn = append(up.WaitsOn, r.Name)
		}
	}
}

// folders are the ones it may work in besides its own.
func (r record) folders() (out []string) {
	for _, u := range r.Allowed {
		if u.Type != "addDirectories" {
			continue
		}
		for _, d := range u.Dirs {
			if filepath.IsAbs(d) && !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
	}
	return out
}

type kept struct {
	record
	at   time.Time
	size int64
}

// records are Claude Desktop's, by its own id. A file is read again only after a change.
func (c *claude) records() map[string]record {
	files, _ := filepath.Glob(filepath.Join(c.desktop, "*", "*", "local_*.json"))
	out, seen := map[string]record{}, map[string]kept{}
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil || c.now().Sub(st.ModTime()) > keepFor {
			continue
		}
		k, ok := c.read[f]
		if !ok || !k.at.Equal(st.ModTime()) || k.size != st.Size() {
			var r record
			b, err := os.ReadFile(f)
			if err == nil && json.Unmarshal(b, &r) == nil && r.ID != "" {
				k = kept{r, st.ModTime(), st.Size()}
			} else if !ok { // being written, or not ours; what was known of it stays
				continue
			}
		}
		seen[f], out[k.ID] = k, k.record
	}
	c.read = seen
	return out
}

// family adds what claude's own list doesn't say: which session another was started from, and the recent ones
// that nobody has open. Archived ones stay away. parents, from
// (session.Session has both) and known are by Claude's id.
func (c *claude) family(awake []listing) (asleep []listing, parents, from map[string]string, known map[string]record) {
	recs := c.records()
	on := map[string]bool{}
	for _, l := range awake {
		on[l.ID] = true
	}
	// The head is the first of a family that is still shown; all others are directly under it.
	// near is the closest one instead.
	near := func(r record) record {
		seen := map[string]bool{r.ID: true}
		for up, ok := recs[r.from()]; ok && !seen[up.ID]; up, ok = recs[up.from()] {
			seen[up.ID] = true
			if !up.Archived {
				return up
			}
		}
		return r
	}
	head := func(r record) record {
		h, seen := r, map[string]bool{}
		for up, ok := recs[r.from()]; ok && !seen[up.ID]; up, ok = recs[up.from()] {
			seen[up.ID] = true
			if !up.Archived {
				h = up
			}
		}
		return h
	}
	parents, from, known = map[string]string{}, map[string]string{}, map[string]record{}
	for _, r := range recs {
		if r.Claude == "" || r.Archived && !on[r.Claude] {
			continue
		}
		known[r.Claude] = r
		if !on[r.Claude] {
			if r.Title == "" || r.Spawned.Side {
				continue
			}
			if _, err := os.Stat(r.CWD); err != nil { // on another computer, or its folder is gone
				continue
			}
			asleep = append(asleep, listing{CWD: r.CWD, Name: r.Title, ID: r.Claude, StartedAt: r.ActiveAt, Status: session.Asleep})
		}
		if h := head(r); h.ID != r.ID {
			parents[r.Claude] = h.Claude
			if n := near(r); n.ID != h.ID && n.ID != r.ID {
				from[r.Claude] = n.Claude
			}
		}
	}
	return asleep, parents, from, known
}
