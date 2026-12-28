package localvoice

import "math"

// Audio everywhere in this package is 16 kHz mono float32, cut in frames of 20 ms.
const (
	Rate      = 16000
	frameLen  = Rate / 50
	pauseLen  = 30 // frames of quiet that end a sentence: 0.6 s
	startLen  = 5  // voiced frames, of the last startLen+2, that start one: 0.1 s
	preroll   = 15 // frames kept from before the start: 0.3 s
	minVoiced = 8  // fewer voiced frames than this is a click, not speech
)

type vadEvent int

const (
	none  vadEvent = iota
	begin          // somebody started talking
	end            // and paused for pauseLen
)

// vad finds where speech starts and pauses, from loudness over a noise floor it keeps learning. It
// only cuts the audio up; whisper.cpp's own speech model has the last word on what is speech.
type vad struct {
	floor   float64 // dBFS
	recent  []bool
	talking bool
	quiet   int
	voiced  int
	seen    int
}

func newVAD() *vad { return &vad{floor: -50} }

func (v *vad) push(frame []float32) vadEvent {
	db := loudness(frame)
	// The first 0.2 s tell a noisy room from a quiet one; the cap is for somebody already talking.
	if v.seen++; v.seen <= 10 {
		if v.seen == 1 || db < v.floor {
			v.floor = min(db, -38)
		}
	}
	over := 10.0
	if v.talking {
		over = 6
	}
	loud := db > max(v.floor+over, -48)

	// The floor drops fast to a quieter room and rises slowly, slower still while someone talks.
	switch {
	case db < v.floor:
		v.floor += (db - v.floor) * 0.2
	case v.talking:
		v.floor += 0.004
	default:
		v.floor += 0.04
	}
	v.floor = min(max(v.floor, -75), -25)

	if !v.talking {
		v.recent = append(v.recent, loud)
		if len(v.recent) > startLen+2 {
			v.recent = v.recent[1:]
		}
		n := 0
		for _, l := range v.recent {
			if l {
				n++
			}
		}
		if n < startLen {
			return none
		}
		v.talking, v.quiet, v.voiced, v.recent = true, 0, n, nil
		return begin
	}
	if loud {
		v.quiet = 0
		v.voiced++
		return none
	}
	v.quiet++
	if v.quiet < pauseLen {
		return none
	}
	v.talking = false
	return end
}

func loudness(frame []float32) float64 {
	var sum float64
	for _, s := range frame {
		sum += float64(s) * float64(s)
	}
	return 10 * math.Log10(sum/float64(max(1, len(frame)))+1e-9)
}
