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
	// Doubt: too short or too noisy to be sure it is the owner's voice. Not good enough for a yes.
	Doubt bool `json:"doubt,omitempty"`
	// Dropped is what somebody else said, left out on purpose. It comes alone, after the final transcript
	// it was cut from, and is only for showing.
	Dropped string `json:"dropped,omitempty"`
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

// VoiceOptions are the owner's choices.
type VoiceOptions struct {
	OnlyMe  bool   // listen to the learned voice alone
	Speaker string // who speaks: "" is the system's voice, else a VoiceName.ID
}

// VoiceExtras is what a Voice can do beyond hearing and speaking, and what that still needs.
type VoiceExtras struct {
	// MineMB and SpeakersMB are downloads left before a voice can be learned, and before the natural
	// speakers work; 0 when they are there.
	MineMB     int         `json:"mineMB"`
	SpeakersMB int         `json:"speakersMB"`
	Learned    string      `json:"learned"` // when the owner's voice was learned, RFC 3339; "" not yet
	Speakers   []VoiceName `json:"speakers"`
}

type VoiceName struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// VoiceTuner is a Voice that can learn its owner's voice and speak with different ones.
type VoiceTuner interface {
	Tune(VoiceOptions)
	Extras() VoiceExtras
	// InstallExtra fetches "mine" or "speakers", reporting 0-100.
	InstallExtra(ctx context.Context, id string, progress func(percent int)) error
	// Learn listens until it has heard enough of one person, reporting how much from 0 to 1. Only the
	// numbers that describe the voice are kept, never the sound.
	Learn(ctx context.Context, progress func(part float64)) error
	Forget() error
}
