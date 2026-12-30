package acpagent

import (
	"strings"
	"testing"
	"time"
)

// A program that is slow the first time is shown as starting, and then its sessions are there.
func TestStillStarting(t *testing.T) {
	p := Grok()
	p.command = func() ([]string, error) { return []string{"/bin/sleep", "30"}, nil }
	p.now = time.Now
	s := time.Now()
	if _, err := p.list(t.Context()); err == nil || !strings.Contains(err.Error(), "still starting") || time.Since(s) > slow+time.Second {
		t.Fatal(err, time.Since(s))
	}
}
