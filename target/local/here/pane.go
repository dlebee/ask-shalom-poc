package here

import (
	"encoding/json"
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

// Pane is what one of them wrote.
type Pane struct {
	Note  string         `json:"note,omitempty"`
	Part  *int           `json:"percent,omitempty"`
	Count *session.Count `json:"count,omitempty"`
	At    time.Time      `json:"at,omitzero"`
	Page  string         `json:"page,omitempty"`
	Since time.Time      `json:"since,omitzero"` // of the page
}

// Panes are all of them, by the id a program has for the session, in a file of the app's.
func Panes(file string) map[string]Pane {
	out := map[string]Pane{}
	if b, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// On puts it on the session, as far as it still holds.
func (p Pane) On(s *session.Session) {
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

// SetPane keeps what the session with that id wrote. One caller at a time.
func SetPane(file, id string, news session.PaneNews) error {
	all := Panes(file)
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
	return Keep(file, all)
}

// Keep writes one of the app's files about sessions.
func Keep(file string, v any) error {
	b, err := json.Marshal(v)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(file), 0o700)
	}
	if err == nil {
		err = os.WriteFile(file+".part", b, 0o600)
	}
	if err == nil {
		err = os.Rename(file+".part", file)
	}
	return err
}
