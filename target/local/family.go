package local

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

// keepFor: a record not written for this long is left alone. There can be hundreds, 150 KB each.
const keepFor = 14 * 24 * time.Hour

const asleepNote = "Asleep: Claude isn't running it. Open it in Claude to go on with it."

// record is what Claude Desktop keeps about a session, only the fields that say what it is and where it came
// from. The format isn't documented: whatever can't be read is as if it weren't there.
type record struct {
	ID        string `json:"sessionId"`
	Claude    string `json:"cliSessionId"`
	Title     string `json:"title"`
	CWD       string `json:"cwd"`
	Archived  bool   `json:"isArchived"`
	CreatedAt int64  `json:"createdAt"` // ms
	Fork      string `json:"forkedFromSessionId"`
	Spawned   struct {
		From string `json:"sessionId"`
		Side bool   `json:"btw"` // a side chat
	} `json:"spawnedFrom"`
}

func (r record) from() string {
	if r.Fork != "" {
		return r.Fork
	}
	return r.Spawned.From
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

// family adds what claude's own list doesn't say: which session another was started from, and those of a
// family that are asleep, while one of it is awake. Archived ones stay away. parents are by Claude's id.
func (c *claude) family(awake []listing) (asleep []listing, parents map[string]string) {
	recs := c.records()
	on := map[string]bool{}
	for _, l := range awake {
		on[l.ID] = true
	}
	// The head is the first of a family that is still shown; all others are directly under it.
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
	alive := map[string]bool{} // heads with somebody awake
	for _, r := range recs {
		if on[r.Claude] {
			alive[head(r).ID] = true
		}
	}
	parents = map[string]string{}
	for _, r := range recs {
		h := head(r)
		if r.Claude == "" || !alive[h.ID] || r.Archived && !on[r.Claude] {
			continue
		}
		if !on[r.Claude] {
			if r.Title == "" || r.Spawned.Side {
				continue
			}
			asleep = append(asleep, listing{CWD: r.CWD, Name: r.Title, ID: r.Claude, StartedAt: r.CreatedAt, Status: session.Asleep})
		}
		if h.ID != r.ID {
			parents[r.Claude] = h.Claude
		}
	}
	return asleep, parents
}
