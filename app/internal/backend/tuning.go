package backend

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom"
)

type (
	VoiceExtras = shalom.VoiceExtras
	VoiceName   = shalom.VoiceName
)

// VoiceLoad is how far a voice download is: ID is "mine" or "speakers", Percent -1 when it is over.
type VoiceLoad struct {
	ID      string `json:"id"`
	Percent int    `json:"percent"`
}

var errNoTuner = errors.New("this voice has nothing to set")

func (b *Backend) tuner() (shalom.VoiceTuner, bool) {
	t, ok := b.w.Voice.(shalom.VoiceTuner)
	return t, ok
}

// tuneVoice gives the settings to the voice.
func (b *Backend) tuneVoice() {
	if t, ok := b.tuner(); ok {
		v := b.st.get().Voice
		t.Tune(shalom.VoiceOptions{OnlyMe: v.OnlyMe, Speaker: v.Speaker, Speed: v.Speed})
	}
}

func (b *Backend) VoiceExtras() VoiceExtras {
	if t, ok := b.tuner(); ok {
		return t.Extras()
	}
	return VoiceExtras{Speakers: []VoiceName{}}
}

// InstallVoiceExtra downloads "mine" or "speakers"; its progress comes as EventVoiceLoad.
func (b *Backend) InstallVoiceExtra(id string) (VoiceExtras, error) {
	t, ok := b.tuner()
	if !ok {
		return b.VoiceExtras(), errNoTuner
	}
	err := t.InstallExtra(context.Background(), id, func(p int) { b.emit(EventVoiceLoad, VoiceLoad{id, p}) })
	b.emit(EventVoiceLoad, VoiceLoad{id, -1})
	return t.Extras(), err
}

// LearnVoice listens to the owner reading, and from then on hears only them. Progress (0 to 1) comes as
// EventVoiceLearn. StopLearning ends it early, with nothing learned.
func (b *Backend) LearnVoice() (Settings, error) {
	t, ok := b.tuner()
	if !ok {
		return b.st.get(), errNoTuner
	}
	b.StopVoice()
	b.StopSpeaking()
	b.StopLearning()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	b.mu.Lock()
	b.learning = cancel
	b.mu.Unlock()
	if err := t.Learn(ctx, func(p float64) { b.emit(EventVoiceLearn, p) }); err != nil {
		return b.st.get(), err
	}
	return b.voiceSetting(func(v *VoiceSettings) { v.OnlyMe = true })
}

func (b *Backend) StopLearning() {
	b.mu.Lock()
	c := b.learning
	b.learning = nil
	b.mu.Unlock()
	if c != nil {
		c()
	}
}

func (b *Backend) ForgetVoice() (Settings, error) {
	if t, ok := b.tuner(); ok {
		if err := t.Forget(); err != nil {
			return b.st.get(), err
		}
	}
	return b.voiceSetting(func(v *VoiceSettings) { v.OnlyMe = false })
}

func (b *Backend) voiceSetting(f func(*VoiceSettings)) (Settings, error) {
	s, err := b.st.update(func(s *Settings) { f(&s.Voice) })
	b.tuneVoice()
	return s, err
}

// setVoice is Shalom's set_voice: the voice by its name, slower, faster or normal.
func (b *Backend) setVoice(speaker, pace string) (string, error) {
	if pace == "slower" || pace == "faster" { // small models fill in the other one too
		speaker = ""
	} else if speaker != "" {
		pace = ""
	}
	x := b.VoiceExtras()
	i := slices.IndexFunc(x.Speakers, func(n VoiceName) bool { return n.ID == strings.ToLower(speaker) })
	if speaker != "" && (i < 0 || x.SpeakersMB > 0) {
		return "", errors.New("that voice isn't here. The natural voices are installed in Settings, under Voice")
	}
	s, err := b.voiceSetting(func(v *VoiceSettings) {
		if speaker != "" {
			v.Speaker = x.Speakers[i].ID
		}
		if v.Speed <= 0 {
			v.Speed = 1
		}
		switch pace {
		case "slower":
			v.Speed -= 0.15
		case "faster":
			v.Speed += 0.15
		case "normal":
			v.Speed = 1
		}
		v.Speed = math.Round(max(minSpeed, min(maxSpeed, v.Speed))*100) / 100
	})
	if err != nil {
		return "", err
	}
	b.emit(EventSettings, s)
	who, _, _ := strings.Cut(s.Voice.Speaker, " ")
	if who == "" {
		who = "this Mac's voice"
	}
	return fmt.Sprintf("You speak as %s now, at %g times the normal speed.", who, s.Voice.Speed), nil
}

const minSpeed, maxSpeed = 0.7, 1.6

// TrySpeaker lets you hear a speaker without choosing it.
func (b *Backend) TrySpeaker(id string) error {
	t, ok := b.tuner()
	if !ok {
		return errNoTuner
	}
	t.Tune(shalom.VoiceOptions{OnlyMe: b.st.get().Voice.OnlyMe, Speaker: id, Speed: b.st.get().Voice.Speed})
	defer b.tuneVoice()
	return b.ReadAloud("speaker:"+id, "Hey, it's Shalom. Reviewer just finished the pipeline report. Want me to open it?")
}
