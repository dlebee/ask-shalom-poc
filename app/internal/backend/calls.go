package backend

import (
	"encoding/json"
	"log"
	"math"
	"os"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// This file measures what calls with GPT Live take. OpenAI doesn't tell it apart from the rest of the ChatGPT plan, so there
// are two hints: their length by the price list, and how far the plan's percentage moved while they were on. That one is in
// whole numbers, and has in it whatever else used the plan at the time.

// afterCall is how long the plan takes to know of a call.
var afterCall = time.Minute

// Call is one of them.
type Call struct {
	Start int64 `json:"start"` // ms
	Time  int64 `json:"time"`  // ms, connected
	// The percentage of the ChatGPT plan before and after, where it could be read. The plan started anew in between when
	// Resets differ.
	Before *PlanMark `json:"before,omitempty"`
	After  *PlanMark `json:"after,omitempty"`
}

type PlanMark struct {
	Percent float64 `json:"percent"`
	Resets  int64   `json:"resets"`
}

// CallStats are the calls of a period.
type CallStats struct {
	Count   int     `json:"count"`
	Time    int64   `json:"time"`    // ms
	Dollars float64 `json:"dollars"` // by OpenAI's price list
	// Points is how far the plan's percentage moved during those of which that is known: Measured, in ms.
	Points   float64 `json:"points"`
	Measured int64   `json:"measured"`
}

type calls struct {
	mu     sync.Mutex
	path   string // "": they aren't kept, as with made-up data
	list   []Call
	loaded bool
}

func (c *calls) load() { // c.mu is held
	if c.loaded {
		return
	}
	c.loaded = true
	if c.path == "" {
		return
	}
	if j, err := os.ReadFile(c.path); err == nil {
		if err := json.Unmarshal(j, &c.list); err != nil {
			log.Printf("the list of calls can't be read: %v", err)
			_ = os.Rename(c.path, c.path+".unreadable")
			c.list = nil
		}
	}
}

func (c *calls) all() []Call {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	return append([]Call(nil), c.list...)
}

func (c *calls) save() { // c.mu is held
	if c.path == "" {
		return
	}
	if err := here.Keep(c.path, c.list); err != nil {
		log.Printf("the list of calls can't be kept: %v", err)
	}
}

func callsFrom(all []Call, day string) (s CallStats) {
	for _, x := range all {
		if time.UnixMilli(x.Start).Format(time.DateOnly) < day {
			continue
		}
		s.Count++
		s.Time += x.Time
		if x.Before != nil && x.After != nil && sameWeek(x.Before.Resets, x.After.Resets) {
			s.Points += max(0, x.After.Percent-x.Before.Percent)
			s.Measured += x.Time
		}
	}
	s.Dollars = math.Round(float64(s.Time)/60_000*perMinute*100) / 100
	return s
}

// sameWeek: the time a plan starts anew is told a little differently each time.
func sameWeek(a, b int64) bool { return max(a-b, b-a) < time.Hour.Milliseconds() }

// callMeter follows the calls of one time the voice is on: the wake word can begin several.
type callMeter struct {
	b  *Backend
	mu sync.Mutex
	on *meteredCall
}

type meteredCall struct {
	start  int64
	ring   int
	base   time.Duration // on calls before it
	told   time.Duration // and with it, as last heard at heard
	heard  time.Time
	before chan *PlanMark
}

// at is told at each change, so that what a call took is known even when the app is quit in the middle.
func (m *callMeter) at(s shalom.LiveState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.on != nil && (!s.On || s.Ring != m.on.ring) {
		m.done(max(s.Time, m.on.told))
	}
	if !s.On {
		return
	}
	if m.on == nil {
		c := &meteredCall{start: time.Now().UnixMilli(), ring: s.Ring, base: s.Time, told: s.Time, before: make(chan *PlanMark, 1)}
		m.on = c
		go func() { c.before <- m.b.planMark() }()
	}
	if c := m.on; s.Time > c.told {
		c.told, c.heard = s.Time, time.Now()
		m.put(c.start, func(x *Call) { x.Time = (c.told - c.base).Milliseconds() })
	}
}

// end is when the voice is turned off, which nobody tells the time of.
func (m *callMeter) end() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c := m.on; c != nil {
		t := c.told
		if !c.heard.IsZero() {
			t += time.Since(c.heard)
		}
		m.done(t)
	}
}

func (m *callMeter) done(t time.Duration) { // m.mu is held
	c := m.on
	m.on = nil
	if t <= c.base { // it never connected
		return
	}
	m.put(c.start, func(x *Call) { x.Time = (t - c.base).Milliseconds() })
	go func() {
		before := <-c.before
		time.Sleep(afterCall)
		after := m.b.planMark()
		m.put(c.start, func(x *Call) { x.Before, x.After = before, after })
	}()
}

func (m *callMeter) put(start int64, f func(*Call)) {
	c := &m.b.calls
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	i := len(c.list) - 1
	for i >= 0 && c.list[i].Start != start {
		i--
	}
	if i < 0 {
		c.list = append(c.list, Call{Start: start})
		i = len(c.list) - 1
	}
	f(&c.list[i])
	c.save()
}

// planMark is where the ChatGPT plan is now, nil when that can't be read.
func (b *Backend) planMark() *PlanMark {
	for _, a := range b.usage(true).Accounts {
		if a.Name != "ChatGPT" || a.Error != "" {
			continue
		}
		var m *PlanMark
		for _, l := range a.Limits { // the longest: the week
			if m == nil || l.Resets > m.Resets {
				m = &PlanMark{l.Percent, l.Resets}
			}
		}
		return m
	}
	return nil
}
