package backend

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/usage"
	"github.com/dlebee/ask-shalom-poc/shalom"
)

func TestCallMeter(t *testing.T) {
	was := afterCall
	afterCall = 0
	defer func() { afterCall = was }()
	file := filepath.Join(t.TempDir(), "calls.json")
	b := &Backend{w: Wiring{Usage: func(context.Context) []usage.Account {
		return []usage.Account{{Name: "Claude", Limits: []usage.Limit{{Percent: 50, Resets: 9}}}, {Name: "ChatGPT", Limits: []usage.Limit{{Percent: 80, Resets: 5}, {Percent: 9, Resets: 7}}}}
	}}}
	b.calls.path = file
	m := &callMeter{b: b}
	m.at(shalom.LiveState{Phase: "waiting"})
	m.at(shalom.LiveState{Phase: "calling", On: true, Ring: 1})
	m.at(shalom.LiveState{Phase: "listening", On: true, Ring: 1, Time: 30 * time.Second})
	if got := (&calls{path: file}).all(); len(got) != 1 || got[0].Time != 30_000 {
		t.Fatalf("it is kept while the call is on: %+v", got)
	}
	m.at(shalom.LiveState{Phase: "waiting", Ring: 1, Time: 60 * time.Second})
	time.Sleep(3 * time.Millisecond)
	m.at(shalom.LiveState{Phase: "calling", On: true, Ring: 2, Time: 60 * time.Second})
	m.at(shalom.LiveState{Phase: "listening", On: true, Ring: 2, Time: 80 * time.Second})
	m.end()
	m.end()
	time.Sleep(3 * time.Millisecond)
	m.at(shalom.LiveState{Phase: "calling", On: true, Ring: 3, Time: 80 * time.Second}) // it never connects
	m.end()

	var got []Call
	for range 200 {
		if got = (&calls{path: file}).all(); len(got) == 2 && got[0].After != nil && got[1].After != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(got) != 2 || got[0].Time != 60_000 || got[1].Time < 20_000 || got[1].Time > 21_000 {
		t.Fatalf("%+v", got)
	}
	if got[0].Before == nil || got[0].Before.Percent != 9 || got[0].After == nil {
		t.Errorf("the plan's week, not its shorter limits: %+v", got[0])
	}
}

func TestCallsFrom(t *testing.T) {
	day := func(d int) int64 { return time.Date(2026, 12, d, 12, 0, 0, 0, time.Local).UnixMilli() }
	week := int64(7 * 24 * time.Hour / time.Millisecond)
	s := callsFrom([]Call{
		{Start: day(1), Time: 600_000},
		{Start: day(20), Time: 600_000, Before: &PlanMark{4, week}, After: &PlanMark{6, week + 900}},
		{Start: day(21), Time: 60_000, Before: &PlanMark{90, week}, After: &PlanMark{1, 2 * week}}, // it started anew
		{Start: day(22), Time: 60_000},
	}, "2026-12-20")
	if s.Count != 3 || s.Time != 720_000 || s.Dollars != 0.6 || s.Points != 2 || s.Measured != 600_000 {
		t.Errorf("%+v", s)
	}
}
