package backend

import (
	"testing"
	"time"
)

func TestAsksSnooze(t *testing.T) {
	now := time.Date(2026, 12, 30, 20, 0, 0, 0, time.UTC)
	for text, want := range map[string]int{
		"Snooze this.": usual,
		"Shalom, snooze it for 5 minutes, please":       5,
		"Can you snooze this session for half an hour?": 30,
		"Snooze for an hour":                            60,
		"snooze that session for two hours":             120,
		"Snooze it until tomorrow":                      13 * 60,
		"Remind me about this in ten minutes":           10,
		"Remind me of it again tomorrow morning":        13 * 60,
		"snooze it for forty-five minutes":              45,
		// Work for the session.
		"Add a snooze button for 5 minutes":        0,
		"Snooze this alarm in the tests":           0,
		"Remind me what this does":                 0,
		"Don't snooze it":                          0,
		"Snooze it when the user clicks the clock": 0,
	} {
		if got := asksSnooze(text, now); got != want {
			t.Errorf("%q: %d", text, got)
		}
	}
}
