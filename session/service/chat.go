package service

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

const (
	// chatEvery is the shortest time between two reads of a transcript: reading one can cost the
	// program a second of CPU (`grok export`).
	chatEvery = 2 * time.Second
	// chatSettle: a program may file its last words a little after it shows them, so a transcript is
	// read once more this long after the screen stopped changing.
	chatSettle = 3 * time.Second
)

// chatCache keeps the last transcript read, so many readers cost one read, and a session whose
// screen doesn't change costs none.
type chatCache struct {
	mu      sync.Mutex
	id      string
	read    time.Time   // last read; zero: never
	screen  string      // screen last seen
	changed time.Time   // when it changed
	ended   atomic.Bool // a turn just ended: read again now, not a cached half answer
	msgs    []session.Message
	model   atomic.Value // string: the model in use, by the transcript
	used    atomic.Int64 // tokens in context, by the transcript
	said    atomic.Int64 // when the last thing in it was said, in ms
}

func (c *chatCache) stale(now time.Time) bool {
	if c.read.IsZero() {
		return true
	}
	return c.read.Before(c.changed.Add(chatSettle)) && now.Sub(c.read) >= chatEvery
}

// Chat is the session's conversation from the program's own record.
func (s *Service) Chat(ctx context.Context, name string) (session.Chat, error) {
	ts, err := s.cfg.Tmux.List(ctx)
	if err != nil {
		return session.Chat{}, err
	}
	id, dir, found := "", "", false
	for _, t := range ts {
		if t.Name == name {
			id, dir, found = t.ID, t.Dir, true
		}
	}
	if !found {
		return session.Chat{}, ErrNotFound
	}
	var argv []string
	if id != "" {
		argv = inFolder(dir, s.cfg.Program.Transcript(id))
	}
	if argv == nil {
		return session.Chat{Messages: []session.Message{}}, nil
	}
	s.mu.Lock()
	c := s.chats[name]
	if c == nil || c.id != id {
		c = &chatCache{id: id, msgs: []session.Message{}}
		s.chats[name] = c
	}
	s.mu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	lines, err := s.cfg.Tmux.Capture(ctx, name, 0)
	if err != nil {
		return session.Chat{}, err
	}
	if scr := strings.Join(lines, "\n"); scr != c.screen || c.changed.IsZero() {
		c.screen, c.changed = scr, time.Now()
	}
	if c.ended.Swap(false) || c.stale(time.Now()) {
		rc, out, err := s.runThere(ctx, argv)
		if err != nil {
			return session.Chat{}, fmt.Errorf("transcript: %w", err)
		}
		c.read = time.Now()
		if rc == 0 {
			c.msgs = append([]session.Message{}, s.cfg.Program.ParseTranscript(out)...)
			used, _ := s.cfg.Program.ContextUse(nil, out)
			c.used.Store(int64(used))
			c.model.Store(s.cfg.Program.ModelOn(nil, out))
			if n := len(c.msgs); n > 0 {
				if at, err := time.Parse(time.RFC3339, c.msgs[n-1].At); err == nil {
					c.said.Store(at.UnixMilli())
				}
			}
			for i := range c.msgs { // a record only grows, so its order makes stable ids
				c.msgs[i].ID = fmt.Sprintf("m%d", i+1)
			}
		} else if len(c.msgs) > 0 {
			log.Printf("session %s: transcript command exited %d", name, rc)
		} // else: nothing filed yet, as before the first message or the sign-in
	}
	return session.Chat{Available: true, Messages: c.msgs}, nil
}

// runThere runs argv where the program runs, as loginCheck does, and returns what it printed.
func (s *Service) runThere(ctx context.Context, argv []string) (int, string, error) {
	if !s.cfg.OwnServer {
		return s.cfg.Tmux.Shell(ctx, argv)
	}
	return runHere(ctx, s.cfg.Workdir, argv)
}

// newID is a random UUID (version 4).
func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
