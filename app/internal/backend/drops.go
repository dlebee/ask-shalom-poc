package backend

import (
	"encoding/base64"
	"net/http"
	"strings"
	"sync"
)

type drops struct {
	mu   sync.Mutex
	last int
	all  map[int][]byte // not taken yet
}

// Drop is a file dropped at X, Y of the window. The window takes it with TakeDropped, by its ID.
type Drop struct {
	ID      int    `json:"id"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
	Problem string `json:"problem,omitempty"`
}

const mostDrops = 6 // as many as a message takes

// Dropped tells the window of a file that isn't on the disk any more, such as a screenshot dragged as it was made.
//
//wails:ignore
func (b *Backend) Dropped(data []byte, x, y int, problem string) {
	d := &b.drops
	d.mu.Lock()
	d.last++
	at := Drop{ID: d.last, X: x, Y: y, Problem: problem}
	if problem == "" {
		if d.all == nil {
			d.all = map[int][]byte{}
		}
		d.all[at.ID] = data
		delete(d.all, at.ID-mostDrops)
	}
	d.mu.Unlock()
	b.emit(EventDropped, at)
}

// TakeDropped is that file as a data: URL, once. "": it isn't there.
func (b *Backend) TakeDropped(id int) string {
	b.drops.mu.Lock()
	data, ok := b.drops.all[id]
	delete(b.drops.all, id)
	b.drops.mu.Unlock()
	if !ok {
		return ""
	}
	kind := http.DetectContentType(data)
	if len(data) > 12 && string(data[4:8]) == "ftyp" && strings.HasPrefix(string(data[8:12]), "he") {
		kind = "image/heic" // what a Mac can be set to make
	}
	return "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(data)
}
