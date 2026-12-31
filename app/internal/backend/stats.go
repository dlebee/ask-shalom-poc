package backend

import (
	"context"
	"log"
	"sort"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
)

// How old the numbers may get while someone looks at them.
const statsFor = 20 * time.Second

// statistics are the numbers of all agents that count (target.Counter), as they were read last.
type statistics struct {
	mu       sync.Mutex
	at       time.Time
	all      map[string]agentStats // by target/namespace/agent
	progress StatsProgress
}

type agentStats struct {
	of       PaneRef
	program  StatsProgram
	sessions []session.Stats
}

// StatsProgress is how far the reading is.
type StatsProgress struct {
	Reading bool   `json:"reading"`
	Done    int    `json:"done"` // files
	Total   int    `json:"total"`
	Error   string `json:"error,omitempty"`
}

// StatsView is what was used in a period, the user's days up to today.
type StatsView struct {
	Progress StatsProgress `json:"progress"`
	At       int64         `json:"at"`   // ms; 0: nothing was read yet
	From     string        `json:"from"` // the first day, "2026-12-01"
	Bars     []StatsBar    `json:"bars"`
	Models   []string      `json:"models"` // of all times, the most used first: one keeps its color whatever the period
	// Total has all of it. Helpers is the part of sub-agents in it.
	Total    session.Used `json:"total"`
	Helpers  session.Used `json:"helpers"`
	Sessions []StatsRow   `json:"sessions"`
	// Programs are all that have numbers, of all times. Only is the one shown, "" for all of them.
	Programs []StatsProgram `json:"programs"`
	Only     string         `json:"only"`
	// Calls are those with GPT Live, which take of the ChatGPT plan.
	Calls CallStats `json:"calls"`
}

// StatsProgram is an agent whose sessions are counted.
type StatsProgram struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
}

// StatsBar is one day, or a week in a long period.
type StatsBar struct {
	Day  string       `json:"day"`
	Days int          `json:"days"`
	Used session.Used `json:"used"`
}

// StatsRow is one session in the period, its sub-agents' tokens included.
type StatsRow struct {
	Pane      PaneRef `json:"pane"`
	Listed    bool    `json:"listed"` // it can be opened
	Workspace string  `json:"workspace"`
	Path      string  `json:"path"`
	Output    int64   `json:"output"`
	Tokens    int64   `json:"tokens"`
	Helpers   int64   `json:"helpers"` // tokens, of those
	Messages  int     `json:"messages"`
	Work      int64   `json:"work"` // ms
	Last      int64   `json:"last"`
}

// SessionStats is one session.
type SessionStats struct {
	Progress    StatsProgress `json:"progress"`
	Known       bool          `json:"known"`
	All         session.Used  `json:"all"`   // without its sub-agents
	Today       session.Used  `json:"today"` // the same
	Helpers     session.Used  `json:"helpers"`
	HelperCount int           `json:"helperCount"`
	First       int64         `json:"first"`
	Last        int64         `json:"last"`
}

// longPeriod: from here on a bar is a week.
const longPeriod = 100

// Statistics is what is known now, for the last days (0: all), of one program or of all (""). It never waits: what is old is read anew behind it, and
// EventStats tells how that goes.
func (b *Backend) Statistics(days int, only string) StatsView {
	b.readStats()
	calls := b.calls.all()
	b.stats.mu.Lock()
	defer b.stats.mu.Unlock()
	v := b.stats.view(days, only, time.Now())
	v.Calls = callsFrom(calls, v.From)
	return v
}

func (s *statistics) view(days int, only string, now time.Time) StatsView {
	v := StatsView{Progress: s.progress, Bars: []StatsBar{}, Models: []string{}, Sessions: []StatsRow{}, Programs: []StatsProgram{}}
	for _, a := range s.all {
		if len(a.sessions) > 0 {
			v.Programs = append(v.Programs, a.program)
		}
	}
	sort.Slice(v.Programs, func(i, j int) bool { return v.Programs[i].Label < v.Programs[j].Label })
	all := s.all
	if a, ok := all[only]; ok && len(a.sessions) > 0 {
		all, v.Only = map[string]agentStats{only: a}, only
	}
	if !s.at.IsZero() {
		v.At = s.at.UnixMilli()
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, now.Location()) // noon: no clock change moves it to another day
	first := today
	var ever session.Used
	for _, a := range all {
		for _, x := range a.sessions {
			for _, by := range []map[string]session.Used{x.Days, x.HelperDays} {
				for d, u := range by {
					ever.Add(session.Used{Models: u.Models})
					if t, err := time.ParseInLocation(time.DateOnly, d, now.Location()); err == nil && t.Before(first) {
						first = t.Add(12 * time.Hour)
					}
				}
			}
		}
	}
	for m := range ever.Models {
		v.Models = append(v.Models, m)
	}
	sort.Slice(v.Models, func(i, j int) bool {
		x, y := ever.Models[v.Models[i]].Output, ever.Models[v.Models[j]].Output
		return x > y || x == y && v.Models[i] < v.Models[j]
	})
	if days > 0 {
		first = today.AddDate(0, 0, 1-days)
	}
	v.From = first.Format(time.DateOnly)
	step := 1
	if first.AddDate(0, 0, longPeriod).Before(today) {
		step = 7
		first = first.AddDate(0, 0, -(int(first.Weekday())+6)%7) // weeks begin on Monday
	}
	bar := map[string]int{} // by day
	for d := first; !d.After(today); d = d.AddDate(0, 0, step) {
		n := 0
		for ; n < step && !d.AddDate(0, 0, n).After(today); n++ {
			bar[d.AddDate(0, 0, n).Format(time.DateOnly)] = len(v.Bars)
		}
		v.Bars = append(v.Bars, StatsBar{Day: d.Format(time.DateOnly), Days: n})
	}
	for _, a := range all {
		for _, x := range a.sessions {
			var own, helpers session.Used
			last := ""
			add := func(by map[string]session.Used, to *session.Used) {
				for d, u := range by {
					if i, ok := bar[d]; ok && d >= v.From {
						to.Add(u)
						v.Bars[i].Used.Add(of(u, to == &helpers))
						last = max(last, d)
					}
				}
			}
			add(x.Days, &own)
			add(x.HelperDays, &helpers)
			if last == "" {
				continue
			}
			h := helpers.Tokens()
			v.Helpers.Add(helpers)
			v.Total.Add(own)
			v.Total.Add(of(helpers, true))
			t := own.Tokens()
			t.Add(h)
			p := a.of
			p.Session = x.Name
			v.Sessions = append(v.Sessions, StatsRow{Pane: p, Listed: x.Listed, Workspace: x.Workspace, Path: x.Path, Output: t.Output, Tokens: t.All(), Helpers: h.All(), Messages: own.Messages, Work: own.Work, Last: x.Last})
		}
	}
	sort.Slice(v.Sessions, func(i, j int) bool { return v.Sessions[i].Last > v.Sessions[j].Last })
	return v
}

// of leaves out the time of sub-agents: they work while their session does, and several at once.
func of(u session.Used, helper bool) session.Used {
	if helper {
		u.Work = 0
	}
	return u
}

// SessionStatistics are the numbers of one session of all times. Like Statistics it doesn't wait.
func (b *Backend) SessionStatistics(p PaneRef) SessionStats {
	b.readStats()
	b.stats.mu.Lock()
	defer b.stats.mu.Unlock()
	v := SessionStats{Progress: b.stats.progress}
	today := time.Now().Format(time.DateOnly)
	for _, x := range b.stats.all[statsKey(p)].sessions {
		if !x.Listed || x.Name != p.Session {
			continue
		}
		v.Known, v.First, v.Last, v.HelperCount, v.Today = true, x.First, x.Last, x.Helpers, x.Days[today]
		for _, u := range x.Days {
			v.All.Add(u)
		}
		for _, u := range x.HelperDays {
			v.Helpers.Add(u)
		}
	}
	return v
}

// keepStats reads the numbers now and then, also when nobody looks at them: Claude Code deletes old conversations, and what
// wasn't counted by then is lost.
func (b *Backend) keepStats(ctx context.Context) {
	for wait := time.Minute; ; wait = 6 * time.Hour { // not while the app starts
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
			b.readStats()
		}
	}
}

func statsKey(p PaneRef) string { return p.Target + "/" + p.Namespace + "/" + p.Agent }

// readStats begins to read the numbers of all agents that count, unless they are new enough or that is under way.
func (b *Backend) readStats() {
	s := &b.stats
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.progress.Reading || time.Since(s.at) < statsFor {
		return
	}
	s.progress = StatsProgress{Reading: true}
	go func() {
		ctx := b.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		var why string
		for _, a := range b.Agents() {
			if !a.Counts {
				continue
			}
			p := PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name}
			ss, err := b.countOf(ctx, p)
			if err != nil {
				log.Printf("statistics of %s: %v", a.Name, err)
				why = "The numbers of " + a.Name + " can't be read now: " + err.Error()
				continue // what was known of it stays
			}
			s.mu.Lock()
			if s.all == nil {
				s.all = map[string]agentStats{}
			}
			s.all[statsKey(p)] = agentStats{p, StatsProgram{statsKey(p), a.ProgramLabel, a.Program}, ss}
			s.mu.Unlock()
		}
		s.mu.Lock()
		s.at, s.progress = time.Now(), StatsProgress{Error: why}
		now := s.progress
		s.mu.Unlock()
		b.emit(EventStats, now)
	}()
}

func (b *Backend) countOf(ctx context.Context, p PaneRef) ([]session.Stats, error) {
	sc, err := b.sessions(p)
	if err != nil {
		return nil, err
	}
	defer sc.Close()
	c, ok := sc.(target.Counter)
	if !ok {
		return nil, nil
	}
	var told time.Time
	return c.Stats(ctx, func(done, total int) {
		b.stats.mu.Lock()
		b.stats.progress.Done, b.stats.progress.Total = done, total
		now := b.stats.progress
		b.stats.mu.Unlock()
		if time.Since(told) > 300*time.Millisecond {
			told = time.Now()
			b.emit(EventStats, now)
		}
	})
}
