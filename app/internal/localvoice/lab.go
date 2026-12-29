package localvoice

import "context"

// What the Voice Lab (cmd/voicelab) needs to compare the app's hearing with others.

// Mic is this Mac's microphone: as the app hears it, or raw, without the system's echo and noise clean-up.
func Mic(raw bool) Source { return mic{raw: raw} }

func ReadWAV(path string) ([]float32, error) { return readWAV(path) }

func WAV(samples []float32) []byte { return wavBytes(samples, Rate) }

// Whisper writes down whole recordings with one model, with the app's speech finder, and its hints if wanted.
type Whisper struct{ w whisper }

// NewWhisper uses the app's model from dir, or the one at path alt.
func NewWhisper(dir, alt string) *Whisper { return &Whisper{whisper{dir: dir, alt: alt}} }

func (w *Whisper) Warm() error {
	_, err := w.w.start(context.Background())
	return err
}

func (w *Whisper) Text(ctx context.Context, audio []float32, hints bool) (string, error) {
	w.w.mu.Lock()
	w.w.plain = !hints
	w.w.mu.Unlock()
	return w.w.transcribe(ctx, audio)
}

func (w *Whisper) Close() { w.w.close() }

// HearWith has v write down speech with text instead of its own model. Call it before Listen.
func (v *Voice) HearWith(text func(context.Context, []float32) (string, error)) { v.text = text }
