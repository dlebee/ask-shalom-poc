package backend

import (
	"slices"
	"strings"
	"unicode"

	"github.com/dlebee/ask-shalom-poc/shalom/router"
)

// named is the one session that the words mention by name, nil when there is none or more than one. Spelled as speech
// recognition would, or with a slip in the name itself: "credential vault" is "credentail vault". A name of one word
// is often just a word ("docs"), so it counts only next to "session".
func (b *Backend) named(text string) *PaneRef {
	said := wordsOf(text)
	type hit struct {
		p        PaneRef
		from, to int
	}
	var hits []hit
	b.fl.mu.Lock()
	for _, a := range b.fl.seen {
		for _, s := range a.Sessions {
			name := wordsOf(s.Name)
			for i := 0; len(name) > 0 && i+len(name) <= len(said); i++ {
				to := i + len(name)
				if !slices.EqualFunc(said[i:to], name, near) {
					continue
				}
				if len(name) == 1 && !(i > 0 && said[i-1] == "session") && !(to < len(said) && said[to] == "session") {
					continue
				}
				hits = append(hits, hit{PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: s.Name}, i, to})
			}
		}
	}
	b.fl.mu.Unlock()
	var one *PaneRef
	for _, h := range hits {
		if slices.ContainsFunc(hits, func(o hit) bool { return o.from <= h.from && o.to >= h.to && o.to-o.from > h.to-h.from }) {
			continue // part of a longer name
		}
		if one != nil && *one != h.p {
			return nil
		}
		one = &h.p
	}
	return one
}

// meant is the session a question seems to be about, for the model to know: the one named, else the one whose name
// shares the most telling words with it. "Starmesh node session" is "IPv6 on Starmesh nodes".
func (b *Backend) meant(text string) (agent, session string, ok bool) {
	address := func(p PaneRef) string { return p.Target + "/" + p.Namespace + "/" + p.Agent }
	if p := b.named(text); p != nil {
		return address(*p), p.Session, true
	}
	said := wordsOf(text)
	if !router.AboutStatus(text) && !router.AsksSession(text) && !slices.Contains(said, "session") {
		return "", "", false
	}
	for i := range len(said) - 1 { // "star mesh"
		said = append(said, said[i]+said[i+1])
	}
	best, twice := 0, false
	b.fl.mu.Lock()
	defer b.fl.mu.Unlock()
	for _, a := range b.fl.seen {
		for _, s := range a.Sessions {
			n := 0
			for _, w := range wordsOf(s.Name) {
				if len(w) >= 5 && !common[w] && slices.ContainsFunc(said, func(x string) bool { return near(x, w) }) {
					n += len(w)
				}
			}
			switch {
			case n > best:
				best, twice = n, false
				agent, session = address(PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name}), s.Name
			case n == best:
				twice = true
			}
		}
	}
	return agent, session, best > 0 && !twice
}

// common words say nothing about which session is meant.
var common = map[string]bool{"session": true, "sessions": true, "status": true, "progress": true, "update": true, "doing": true, "going": true, "working": true, "about": true, "there": true, "where": true, "finished": true, "ready": true, "what's": true}

func wordsOf(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// near: the same word, but for a slip or two in a long one.
func near(a, b string) bool {
	x, y := []rune(a), []rune(b)
	most := 0
	switch n := min(len(x), len(y)); {
	case n >= 8:
		most = 2
	case n >= 5:
		most = 1
	}
	if strings.ContainsFunc(a+b, unicode.IsDigit) { // another number is another thing
		most = 0
	}
	if len(x)-len(y) > most || len(y)-len(x) > most {
		return false
	}
	row := make([]int, len(y)+1)
	for j := range row {
		row[j] = j
	}
	for i := range x {
		last := row[0]
		row[0] = i + 1
		for j := range y {
			d := last
			if x[i] != y[j] {
				d = 1 + min(last, row[j], row[j+1])
			}
			last, row[j+1] = row[j+1], d
		}
	}
	return row[len(y)] <= most
}
