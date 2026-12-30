package shalom

import (
	"context"
	"time"
)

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
	// Unclear: the words are a guess, because it was hardly speech. Not good enough to stop an answer being read.
	Unclear bool `json:"unclear,omitempty"`
	// Dropped is what somebody else said, left out on purpose. It comes alone, after the final transcript
	// it was cut from, and is only for showing.
	Dropped string `json:"dropped,omitempty"`
	// Took, on a final one, is from the end of the speech to having its words.
	Took time.Duration `json:"-"`
}

// VoiceMuter is a Voice that can stop hearing for a while, also for a LiveCaller. It goes on listening, to silence.
type VoiceMuter interface{ Mute(on bool) }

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
	OnlyMe  bool    // listen to the learned voice alone
	Speaker string  // who speaks: "" is the system's voice, else a VoiceName.ID
	Speed   float64 // 1 is as it is, 0 the same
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

// LiveCaller holds calls in which one model hears, answers small talk and speaks. Whatever is about
// agents it hands over, and says what comes back. The window carries the sound (WebRTC).
type LiveCaller interface {
	// Problem says why there can be no call, "" when there can.
	Problem() string
	// Call returns when ctx ends, or the call does.
	Call(ctx context.Context, c LiveCall) error
	// Connect gives the answer to the window's WebRTC offer.
	Connect(offer string) (string, error)
	// Sound gives what the model may hear from sample from on, -1 for the call's beginning. It waits a
	// moment for some. loud: the window is playing the model's voice.
	Sound(from int, loud bool) LiveSound
	// Say has the model tell the owner text. False when no call is connected.
	Say(text string) bool
	// Mute says that the user isn't heard on purpose: the call waits for them, also without LiveCall.Wait.
	Mute(on bool)
	// Resume goes on with a call that waits, as the wake word does.
	Resume()
}

type LiveCall struct {
	With  string   // the agent it is a call with, "" for Shalom
	Names []string // likely to be heard
	// Wait: when nobody talks any more, wait for the wake word instead of ending.
	Wait   bool
	Quiet  time.Duration     // how long nobody says anything before it hangs up; 0 is up to it
	Before func() []LiveLine // what was said before this call
	// These are called one at a time.
	State func(LiveState)
	Said  func(l LiveLine, final bool)
	// Ask hands over a request. doubt: these are not quite the words that were heard.
	Ask func(text string, doubt bool)
}

type LiveLine struct {
	Mine bool // the owner's words
	Text string
}

type LiveState struct {
	Phase string        // opening, calling, listening, hearing, answering, waiting (for the wake word)
	Ring  int           // counts the calls; the window connects each
	On    bool          // a call is on, or being connected
	Time  time.Duration // on calls so far
}

type LiveSound struct {
	Next int    `json:"next"`
	PCM  string `json:"pcm"` // 16-bit, 16 kHz, base64
}
