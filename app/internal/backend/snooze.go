package backend

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
)

// A session can be snoozed: until then it isn't shown among the others, and Shalom says nothing about it, whatever
// happens in it. Then it is back, and Shalom says so. Something said to it ends that too.

const longest = 60 * 24 * time.Hour

// Snooze puts a session off until then (ms); 0: not any longer. The session isn't told.
func (b *Backend) Snooze(p PaneRef, until int64) error {
	now := time.Now()
	if until != 0 && (until <= now.UnixMilli() || until > now.Add(longest).UnixMilli()) {
		return fmt.Errorf("it can be snoozed for up to 60 days from now")
	}
	_, err := b.st.update(func(s *Settings) {
		s.Snoozed = snoozed(s.Snoozed, p.key(), until)
		if until != 0 {
			s.Done = marked(s.Done, p, false)
		}
	})
	if err == nil {
		b.emit(EventAgents, b.agents(context.Background()))
	}
	return err
}

// snoozed is all with key until then, or without it.
func snoozed(all map[string]int64, key string, until int64) map[string]int64 {
	out := map[string]int64{}
	for k, at := range all {
		if k != key && time.Since(time.UnixMilli(at)) < longest { // else it is long gone
			out[k] = at
		}
	}
	if until != 0 {
		out[key] = until
	}
	return out
}

// comeBack says which sessions' time is over. When the user isn't there it waits with that until they are.
func (b *Backend) comeBack(agents []AgentView) {
	now := time.Now().UnixMilli()
	all := b.st.get().Snoozed
	over := false
	for _, until := range all {
		over = over || until <= now
	}
	if !over {
		return
	}
	b.mu.Lock()
	onCall := b.voice != nil && b.voice.mode == "call"
	busy := b.speak != nil || b.voice != nil && !onCall
	b.mu.Unlock()
	if busy || b.w.Elsewhere != nil && b.w.Elsewhere(onCall) {
		return
	}
	var says []string
	var route *Route
	for _, a := range agents {
		for _, s := range a.Sessions {
			p := PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: s.Name}
			if until, ok := all[p.key()]; !ok || until > now {
				continue
			}
			mine := false
			_, err := b.st.update(func(st *Settings) { // whoever takes it out says it
				if until, ok := st.Snoozed[p.key()]; ok && until <= now {
					mine = true
					st.Snoozed = snoozed(st.Snoozed, p.key(), 0)
					st.Seen = marked(st.Seen, p, false)
					st.Seen[p.key()] = notSeen
				}
			})
			if err != nil || !mine || s.Archived {
				continue
			}
			who := b.called(p)
			if !a.Computer && len(a.Sessions) > 1 {
				who += ", " + s.Name
			}
			says = append(says, who+" is back from its snooze. "+standsAt(s))
			route = &Route{Dir: "from", Target: p.Target, Namespace: p.Namespace, Agent: p.Agent, Session: p.Session}
		}
	}
	if len(says) == 0 {
		return
	}
	if len(says) > 1 {
		route = nil
	}
	b.mu.Lock()
	b.reminded.at = time.Now() // not the same again right after
	b.mu.Unlock()
	text := strings.Join(says, " ")
	e := b.entry("shalom", text, route, nil)
	b.emit(EventChat, e)
	b.emit(EventAgents, b.agents(context.Background()))
	if onCall {
		b.tell(e.ID, text)
		return
	}
	go func() {
		b.loud.Lock()
		defer b.loud.Unlock()
		_ = b.ReadAloud(e.ID, spoken(text))
	}()
}

func standsAt(s SessionView) string {
	what := ""
	switch {
	case s.State == string(v1.SessionNeedsYou):
		what = "It needs you: " + session.Aloud(strings.TrimPrefix(s.Ask, signIn))
	case s.Waiting != "":
		what = "It waits for you: " + s.Waiting
	case s.State == string(v1.SessionRunning):
		what = "It is working."
	case s.State == string(v1.SessionFailed):
		what = "It failed."
	default:
		what = "It isn't doing anything now."
	}
	if r := []rune(strings.Join(strings.Fields(what), " ")); len(r) > 200 {
		what = string(r[:200]) + "…"
	}
	if !strings.ContainsAny(what[len(what)-1:], ".?!") && !strings.HasSuffix(what, "…") {
		what += "."
	}
	return what
}

// ---- in words ----

const (
	someTime = `(?:for |until |till )?(?:(\d{1,3}|an?|one|two|three|four|five|ten|fifteen|twenty|thirty|forty[ -]five|forty|sixty|half an) (min|mins|minutes?|hours?)|(tomorrow)(?: morning)?)`
	itOrThis = `(?:it|this|that|(?:this|the|that) (?:claude )?session)`
)

var (
	snoozeAsk = regexp.MustCompile(asksTo + `(?:snooze(?: ` + itOrThis + `)?(?: ` + someTime + `)?|remind me (?:about|of) ` + itOrThis + `(?: again)? (?:in )?` + someTime + `)` + forNow)
	counts    = map[string]int{"a": 1, "an": 1, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "ten": 10, "fifteen": 15, "twenty": 20, "thirty": 30, "forty": 40, "forty five": 45, "sixty": 60}
)

const usual = 15 // minutes, when none are said

// asksSnooze: for how many minutes the session of the call shall be put off; 0: that isn't asked.
func asksSnooze(text string, now time.Time) int {
	m := snoozeAsk.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	n, unit, day := strings.ToLower(m[3]+m[6]), strings.ToLower(m[4]+m[7]), m[5]+m[8]
	switch {
	case day != "":
		return int(time.Date(now.Year(), now.Month(), now.Day()+1, 9, 0, 0, 0, now.Location()).Sub(now).Minutes())
	case n == "":
		return usual
	case n == "half an":
		return 30
	}
	many, err := strconv.Atoi(n)
	if err != nil {
		many = counts[strings.ReplaceAll(n, "-", " ")]
	}
	if strings.HasPrefix(unit, "hour") {
		many *= 60
	}
	return many
}

// snoozeFor is Shalom's: for some minutes, as text.
func (b *Backend) snoozeFor(p PaneRef, minutes string) (string, error) {
	n, _ := strconv.Atoi(minutes)
	if n <= 0 {
		n = usual
	}
	until := time.Now().Add(time.Duration(n) * time.Minute)
	if err := b.Snooze(p, until.UnixMilli()); err != nil {
		return "", err
	}
	how := fmt.Sprintf("for %d minutes", n)
	switch {
	case n == 1:
		how = "for a minute"
	case n == 60:
		how = "for an hour"
	case n%60 == 0 && n < 24*60:
		how = fmt.Sprintf("for %d hours", n/60)
	case n > 90:
		if how = "until " + until.Format("3:04 PM"); until.YearDay() != time.Now().YearDay() {
			how = "until " + until.Format("Monday, 3:04 PM")
		}
	}
	return b.called(p) + " is snoozed " + how + ". I'll tell you when it's back.", nil
}

// takenUp ends the snooze of a session that the user says something to.
func (b *Backend) takenUp(p PaneRef) {
	if b.st.get().Snoozed[p.key()] > 0 {
		_, _ = b.st.update(func(s *Settings) { s.Snoozed = snoozed(s.Snoozed, p.key(), 0) })
	}
}
