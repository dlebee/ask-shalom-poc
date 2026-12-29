package localvoice

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"sync/atomic"
	"time"
)

// Source is where sound comes from: the microphone, or a file in tests. Frames of frameLen samples
// arrive as they are heard, until ctx ends and the channel closes.
type Source interface {
	Open(ctx context.Context) (<-chan []float32, error)
}

// muted is a Source that gives silence while off is set. The microphone stays open, so nothing is lost after.
type muted struct {
	Source
	off *atomic.Bool
}

func (m muted) Open(ctx context.Context) (<-chan []float32, error) {
	in, err := m.Source.Open(ctx)
	if err != nil {
		return nil, err
	}
	out := make(chan []float32, 64)
	go func() {
		defer close(out)
		for f := range in {
			if m.off.Load() {
				f = make([]float32, len(f))
			}
			out <- f
		}
	}()
	return out, nil
}

// Mute implements shalom.VoiceMuter.
func (v *Voice) Mute(on bool) { v.off.Store(on) }

// Player plays one WAV file. It returns when the file ends, or with the sound off once ctx ends.
type Player interface {
	Play(ctx context.Context, wav string) error
}

// FileSource plays WAV files (16 kHz mono, 16 bit) into the listener at the speed of real speech,
// then quiet. It stands in for the microphone where nobody can talk to the app.
type FileSource struct{ Paths []string }

func (f FileSource) Open(ctx context.Context) (<-chan []float32, error) {
	var all []float32
	for _, p := range f.Paths {
		s, err := readWAV(p)
		if err != nil {
			return nil, err
		}
		all = append(all, s...)
	}
	out := make(chan []float32, 1500)
	go func() {
		defer close(out)
		tk := time.NewTicker(20 * time.Millisecond)
		defer tk.Stop()
		start := time.Now()
		for n := 1; ; n++ {
			frame := make([]float32, frameLen)
			all = all[copy(frame, all):]
			select {
			case out <- frame:
			case <-ctx.Done():
				return
			}
			if time.Since(start) > time.Duration(n)*20*time.Millisecond { // a busy Mac skips ticks
				continue
			}
			select {
			case <-tk.C:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}

// FilePlayer writes what would be heard into Dir instead of playing it, and takes as long.
type FilePlayer struct{ Dir string }

func (f FilePlayer) Play(ctx context.Context, wav string) error {
	b, err := os.ReadFile(wav)
	if err != nil {
		return err
	}
	name := fmt.Sprintf("%s/spoken-%d", f.Dir, time.Now().UnixMilli())
	i := bytes.Index(b, []byte("fmt ")) // the say command puts padding before it
	if i < 0 || len(b) < i+16 {
		return fmt.Errorf("%s is not a WAV file", wav)
	}
	perSecond := 2 * float64(binary.LittleEndian.Uint32(b[i+12:]))
	length := time.Duration(float64(len(b)-44) / perSecond * float64(time.Second))
	start := time.Now()
	select {
	case <-time.After(length):
	case <-ctx.Done():
		n := 44 + int(time.Since(start).Seconds()*perSecond)/2*2
		b, name = b[:min(n, len(b))], name+"-cut"
	}
	return errors.Join(os.WriteFile(name+".wav", b, 0o600), ctx.Err())
}

func readWAV(path string) ([]float32, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) < 44 || string(b[:4]) != "RIFF" {
		return nil, fmt.Errorf("%s is not a WAV file", path)
	}
	for i := 12; i+8 <= len(b); {
		n := int(binary.LittleEndian.Uint32(b[i+4:]))
		body := b[i+8 : min(len(b), i+8+n)]
		switch string(b[i : i+4]) {
		case "fmt ":
			if len(body) < 16 || binary.LittleEndian.Uint16(body[2:]) != 1 || binary.LittleEndian.Uint32(body[4:]) != Rate || binary.LittleEndian.Uint16(body[14:]) != 16 {
				return nil, fmt.Errorf("%s: want 16 kHz mono, 16 bit", path)
			}
		case "data":
			out := make([]float32, len(body)/2)
			for j := range out {
				out[j] = float32(int16(binary.LittleEndian.Uint16(body[2*j:]))) / 32768
			}
			return out, nil
		}
		i += 8 + n + n%2
	}
	return nil, fmt.Errorf("%s has no sound", path)
}

func wavBytes(samples []float32, rate int) []byte {
	n := len(samples) * 2
	b := make([]byte, 44+n)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+n))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], uint32(rate))
	binary.LittleEndian.PutUint32(b[28:], uint32(rate*2))
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(n))
	for i, s := range samples {
		binary.LittleEndian.PutUint16(b[44+2*i:], uint16(int16(math.Max(-1, math.Min(1, float64(s)))*32767)))
	}
	return b
}
