package backend

import (
	"context"
	"errors"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
)

type Transcript = shalom.Transcript

// VoiceState is what the talk overlay shows.
type VoiceState struct {
	Mode  string `json:"mode"`  // "", ptt, call
	Phase string `json:"phase"` // listening, sending, answering
}

type voiceRun struct {
	cancel context.CancelFunc
	mode   string
	phase  string
	heard  string
	done   chan struct{}
}

func (b *Backend) voiceState() VoiceState {
	return VoiceState{Mode: b.voice.mode, Phase: b.voice.phase}
}

func (b *Backend) setPhase(phase string) {
	b.mu.Lock()
	b.voice.phase = phase
	st := b.voiceState()
	b.mu.Unlock()
	b.emit(EventVoice, st)
}

// StartListening starts push to talk ("ptt": held until StopListening) or a live call ("call":
// every finished sentence goes to Shalom and its answer is spoken, until StopListening).
func (b *Backend) StartListening(mode string) error {
	if mode != "ptt" && mode != "call" {
		return errors.New("mode is ptt or call")
	}
	b.StopVoice()
	ctx, cancel := context.WithCancel(context.Background())
	ch, err := b.w.Voice.Listen(ctx)
	if err != nil {
		cancel()
		return err
	}
	done := make(chan struct{})
	b.mu.Lock()
	b.voice = voiceRun{cancel: cancel, mode: mode, phase: "listening", done: done}
	st := b.voiceState()
	b.mu.Unlock()
	b.emit(EventVoice, st)
	go func() {
		defer close(done)
		for tr := range ch {
			b.mu.Lock()
			b.voice.heard = tr.Text
			b.mu.Unlock()
			b.emit(EventTranscript, tr)
			if mode == "call" && tr.Final && tr.Text != "" {
				b.setPhase("sending")
				entries, _ := b.Send(tr.Text)
				for _, e := range entries {
					b.emit(EventChat, e)
				}
				if len(entries) == 2 {
					b.setPhase("answering")
					_ = b.w.Voice.Speak(ctx, entries[1].Text)
				}
				if ctx.Err() == nil {
					b.setPhase("listening")
				}
			}
		}
	}()
	return nil
}

// StopListening ends listening. In push to talk, what you said goes to Shalom as a message.
func (b *Backend) StopListening() ([]ChatEntry, error) {
	b.mu.Lock()
	run := b.voice
	b.mu.Unlock()
	if run.cancel == nil {
		return nil, nil
	}
	run.cancel()
	<-run.done
	b.mu.Lock()
	heard := b.voice.heard
	b.mu.Unlock()
	var out []ChatEntry
	var err error
	if run.mode == "ptt" && heard != "" {
		b.setPhase("sending")
		out, err = b.Send(heard)
	}
	b.mu.Lock()
	b.voice = voiceRun{}
	st := b.voiceState()
	b.mu.Unlock()
	b.emit(EventVoice, st)
	return out, err
}

// StopVoice drops whatever is being heard, sending nothing ("never mind", Esc).
func (b *Backend) StopVoice() {
	b.mu.Lock()
	run := b.voice
	b.voice = voiceRun{}
	st := b.voiceState()
	b.mu.Unlock()
	if run.cancel != nil {
		run.cancel()
		<-run.done
		b.emit(EventVoice, st)
	}
}

func sessionStart(name, prompt string) session.StartRequest {
	return session.StartRequest{Name: name, Prompt: prompt}
}
