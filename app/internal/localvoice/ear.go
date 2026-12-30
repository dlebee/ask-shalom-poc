package localvoice

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// Ear opens the microphone for a model that hears by itself. When only the owner is to be heard, everybody else is silence.
func (v *Voice) Ear(ctx context.Context) (<-chan []float32, error) {
	if s := v.Setup(); len(s.Missing) > 0 {
		return nil, errors.New(strings.Join(s.Missing, " "))
	}
	in, err := v.src.Open(ctx)
	if err != nil {
		return nil, err
	}
	out := make(chan []float32, 64)
	go func() {
		defer close(out)
		var gate *Gate
		if v.only() != nil { // what is said while this loads waits in the channel
			if gate = NewGate(v.me.dir); gate == nil {
				return
			}
		}
		for f := range in {
			if gate != nil {
				f = gate.Push(f)
			}
			if len(f) > 0 {
				out <- f
			}
		}
	}()
	return out, nil
}

// Words writes down one piece of sound.
func (v *Voice) Words(audio []float32) string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	t, _, err := v.write(ctx, audio)
	if err != nil {
		return ""
	}
	return t
}

// Aloud says whether the app is speaking itself, or was a moment ago.
func (v *Voice) Aloud() bool { return v.aloud() }

// Frames cuts sound into the pieces a Spot takes.
func Frames(x []float32) [][]float32 { return slices.Collect(slices.Chunk(x, frameLen)) }
