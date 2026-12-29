package localvoice

// Spot waits for a wake word: it has every sentence written down while it is being said, and tells where
// the one began in which the word was.
type Spot struct {
	text func(audio []float32) string
	is   func(text string) bool
	hit  func(from int) // samples since the first one pushed

	det    *vad
	buf    []float32 // the present sentence, or what one would begin with
	n      int       // pushed so far
	looked int       // how much of buf was looked at
	due    []look    // sentences and parts of them still to be looked at
	busy   chan look // the one being looked at, nil if none
}

type look struct {
	from int
	x    []float32
	yes  bool
}

func NewSpot(text func([]float32) string, is func(string) bool, hit func(from int)) *Spot {
	return &Spot{text: text, is: is, hit: hit, det: newVAD()}
}

const (
	spotEvery = Rate * 6 / 10
	spotMost  = 4 * Rate // the word is near the beginning, so more isn't looked at
)

// Push takes one frame. hit is called from here.
func (s *Spot) Push(f []float32) {
	s.n += len(f)
	s.buf = append(s.buf, f...)
	ev := s.det.push(f)
	switch have := min(len(s.buf), spotMost); {
	case ev == begin:
		s.looked = 0
	case ev == end || s.det.talking:
		if have-s.looked >= spotEvery || ev == end && have > s.looked {
			l := look{from: s.n - len(s.buf), x: append([]float32(nil), s.buf[:have]...)}
			if k := len(s.due); k > 0 && s.due[k-1].from == l.from { // more of the same: the longer one will do
				s.due[k-1] = l
			} else {
				s.due = append(s.due, l)
			}
			s.looked = have
		}
	}
	if !s.det.talking {
		if k := len(s.buf) - preroll*frameLen; k > 0 {
			s.buf = append([]float32(nil), s.buf[k:]...)
		}
	}
	if s.busy != nil {
		select {
		case l := <-s.busy:
			s.busy = nil
			if l.yes {
				s.Reset()
				s.hit(l.from)
				return
			}
		default:
			return
		}
	}
	if len(s.due) > 0 {
		l, back := s.due[0], make(chan look, 1)
		s.due, s.busy = s.due[1:], back
		go func() {
			l.yes = s.is(s.text(l.x))
			back <- l
		}()
	}
}

// Skip counts sound it isn't to look at.
func (s *Spot) Skip(n int) { s.n += n }

// Reset forgets what was said so far.
func (s *Spot) Reset() {
	s.det, s.buf, s.looked, s.due, s.busy = newVAD(), nil, 0, nil, nil
}
