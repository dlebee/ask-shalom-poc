package shalom

import "context"

// Voice turns speech into turns and turns into speech. Two modes: push to talk (a transcript
// becomes a chat message) and a live call (continuous, interruptible). An audio-native model may
// replace both halves.
type Voice interface {
	// Listen yields partial and final transcripts until ctx ends.
	Listen(ctx context.Context) (<-chan Transcript, error)
	Speak(ctx context.Context, text string) error
}

type Transcript struct {
	Text  string `json:"text"`
	Final bool   `json:"final"`
}
