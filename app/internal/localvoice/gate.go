package localvoice

import "path/filepath"

// Gate lets one person's voice through while they are still talking, for a model that listens to sound
// as it comes. Everything else becomes silence. It holds a sentence's start back until it knows whose
// voice it is, then stays close behind. Two people at once are not taken apart.
//
// In a real call of 2026-12-28 with others in the room, pieces of 1.2 s of the owner's voice were mostly 0.22
// to 0.50 like the lesson, those of others -0.08 to 0.20.
type Gate struct {
	like func(x []float32) float64

	det    *vad
	buf    []float32 // not yet given out, after what the next look back needs
	base   int       // samples dropped before buf
	pos    int       // given out so far
	start  int       // where the present voice began, -1 while nobody talks
	voiced int       // where its last loud frame ended
	open   bool
}

const (
	gateStep  = Rate / 5
	gateSpan  = Rate * 12 / 10 // what one look takes in
	gateFirst = Rate * 9 / 10  // how much of a new voice is heard before deciding
	gateNext  = Rate * 3 / 10  // how far ahead it looks once it is the owner's
	gateBreak = 10             // quiet frames after which it may be somebody else
	gateOpen  = 0.24
	gateStay  = 0.17
)

// NewGate needs the owner's voice, learned before (Learn) into the folder that holds dir.
func NewGate(dir string) *Gate {
	p := &person{dir: filepath.Clean(dir)}
	me := p.learned()
	if me == nil {
		return nil
	}
	p.like(me, make([]float32, Rate)) // load the model now
	_, _ = p.matcher()
	return newGate(func(x []float32) float64 { return p.like(me, x) })
}

func newGate(like func([]float32) float64) *Gate {
	return &Gate{like: like, det: newVAD(), start: -1}
}

// Push takes one frame and gives what is decided by now: as many samples as went in, some time later.
func (g *Gate) Push(f []float32) []float32 {
	g.buf = append(g.buf, f...)
	n := g.base + len(g.buf)
	was := g.det.quiet
	switch g.det.push(f) {
	case begin:
		g.start, g.voiced = max(g.pos, n-preroll*frameLen), n
	case end:
		// Its end is given out below; nobody talks after that.
	default:
		if g.det.talking && g.det.quiet == 0 {
			if was >= gateBreak { // after a short pause it may be another person
				g.start = max(g.pos, n-3*frameLen)
			}
			g.voiced = n
		}
	}
	var out []float32
	give := func(k int, pass bool) {
		x := make([]float32, k)
		if pass {
			copy(x, g.buf[g.pos-g.base:])
		}
		out = append(out, x...)
		g.pos += k
	}
	for g.pos < n {
		if g.start < 0 || g.pos < g.start || g.pos >= g.voiced {
			switch {
			case g.start >= 0 && g.pos < g.start:
				give(min(n, g.start)-g.pos, false)
			case g.det.talking && g.det.quiet < gateBreak: // a gap between words: not over yet
				return g.trim(out)
			case !g.det.talking && g.pos >= g.voiced:
				g.start, g.open = -1, false
				if k := n - preroll*frameLen - g.pos; k > 0 { // keep what a new voice would begin with
					give(k, false)
				}
				return g.trim(out)
			default:
				if k := n - 3*frameLen - g.pos; k > 0 {
					give(k, false)
				}
				return g.trim(out)
			}
			continue
		}
		ahead := gateFirst
		if g.open {
			ahead = gateNext
		}
		over := !g.det.talking || g.det.quiet >= gateBreak // no more of it will come
		if n-g.pos < ahead && !over {
			break
		}
		from := g.start
		if g.open {
			from = max(from, g.pos-gateSpan+gateNext)
		} else {
			from = max(from, g.pos-gateSpan/4)
		}
		from = max(from, g.base)
		to := min(from+gateSpan, n)
		if over {
			to = min(to, g.voiced)
			from = max(g.start, g.base, min(from, to-gateSpan))
		}
		l := g.like(g.buf[from-g.base : to-g.base])
		least := gateOpen
		if g.open {
			least = gateStay
		} else if to-from < Rate*6/10 {
			least = likeHim // so little voice says less
		}
		g.open = l >= least
		give(min(gateStep, g.voiced-g.pos), g.open)
	}
	return g.trim(out)
}

// Talking tells whether the owner is, as far as it knows by now.
func (g *Gate) Talking() bool { return g.open && g.det.talking && g.det.quiet == 0 }

func (g *Gate) trim(out []float32) []float32 {
	if k := g.pos - 2*gateSpan - g.base; k > Rate {
		g.buf = append([]float32(nil), g.buf[k:]...)
		g.base += k
	}
	return out
}
