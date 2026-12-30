package local

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

// What sessions of this computer write on their panes (app/internal/door brings it), as agents elsewhere do with shalom-pane.

const (
	noteLasts = 10 * time.Minute // when a session forgets about its line, the background model says it again
	paneLasts = 24 * time.Hour
)

type pane struct {
	Note  string         `json:"note,omitempty"`
	Part  *int           `json:"percent,omitempty"`
	Count *session.Count `json:"count,omitempty"`
	At    time.Time      `json:"at,omitzero"`
	Page  string         `json:"page,omitempty"`
	Since time.Time      `json:"since,omitzero"` // of the page
}

func (c *claude) panesFile() string { return filepath.Join(filepath.Dir(c.done), "panes.json") }

func (c *claude) panes() map[string]pane {
	out := map[string]pane{}
	if b, err := os.ReadFile(c.panesFile()); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// on puts it on the session, as far as it still holds.
func (p pane) on(s *session.Session) {
	if time.Since(p.At) < noteLasts {
		s.Note, s.Progress, s.Count = p.Note, p.Part, p.Count
	}
	if p.Page == "" {
		return
	}
	if st, err := os.Stat(p.Page); err == nil && time.Since(later(p.Since, st.ModTime())) < paneLasts {
		s.Page = &session.Page{Path: p.Page, Version: fmt.Sprint(st.ModTime().UnixNano())}
	}
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// SetPane keeps what the session with that id wrote.
func (c *client) SetPane(ctx context.Context, id string, news session.PaneNews) error {
	rows, err := c.c.list(ctx)
	if err != nil {
		return err
	}
	known := false
	for _, r := range rows {
		known = known || r.id == id
	}
	if id == "" || !known {
		return errors.New("Ask Shalom doesn't show this session")
	}
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	all := c.c.panes()
	for k, p := range all {
		if time.Since(later(p.At, p.Since)) > paneLasts {
			delete(all, k)
		}
	}
	p := all[id]
	if news.Page != nil {
		p.Page, p.Since = *news.Page, time.Now()
	} else {
		p.Note, p.Part, p.Count, p.At = news.Note, news.Percent, news.Count, time.Now()
	}
	all[id] = p
	return keep(c.c.panesFile(), all)
}
