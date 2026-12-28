package shalom

import "context"

// Voice turns speech into turns and turns into speech. Two modes: click to talk (a transcript
// becomes a chat message) and a live call (continuous, interruptible). An audio-native model may
// replace both halves.
type Voice interface {
	// Listen yields partial and final transcripts until ctx ends. Whatever was being said then still
	// comes as a final one, and the channel closes: read it to the end. A partial with no text means
	// somebody has just started talking, which is the moment to stop speaking.
	Listen(ctx context.Context) (<-chan Transcript, error)
	// Speak returns once text was spoken, or as soon as ctx ends, with the sound already off.
	Speak(ctx context.Context, text string) error
}

type Transcript struct {
	Text  string `json:"text"`
	Final bool   `json:"final"`
}

// VoiceSetup says what a Voice still needs before it can listen.
type VoiceSetup struct {
	Ready bool `json:"ready"`
	// Missing are the things only the user can put right, in plain words.
	Missing []string `json:"missing"`
	// DownloadMB is the size of what Install fetches; 0 when there is nothing to fetch.
	DownloadMB int `json:"downloadMB"`
	// Percent is the running download's progress; -1 when none is running.
	Percent int `json:"percent"`
}

// VoicePreparer is a Voice that needs tools or models on this machine.
type VoicePreparer interface {
	Setup() VoiceSetup
	// Install downloads what is missing, reporting 0-100.
	Install(ctx context.Context, progress func(percent int)) error
}

// VoiceHinter takes names it is likely to hear (agents, sessions), so it spells them right.
type VoiceHinter interface{ Hint(names []string) }
