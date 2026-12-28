package service

import (
	"regexp"
	"testing"
	"time"
)

func TestChatStale(t *testing.T) {
	t0 := time.Now()
	at := func(s float64) time.Time { return t0.Add(time.Duration(s * float64(time.Second))) }
	for _, c := range []struct {
		name          string
		read, changed float64
		never         bool
		now           float64
		want          bool
	}{
		{"never read", 0, 0, true, 1, true},
		{"changed, but just read", 9, 10, false, 10.5, false},
		{"changed, read a while ago", 7, 10, false, 10, true},
		{"read right after the last change: once more", 10.5, 10, false, 13, true},
		{"settled", 13, 10, false, 60, false},
	} {
		cc := chatCache{read: at(c.read), changed: at(c.changed)}
		if c.never {
			cc.read = time.Time{}
		}
		if got := cc.stale(at(c.now)); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	if id := newID(); !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(id) {
		t.Error(id)
	}
}
