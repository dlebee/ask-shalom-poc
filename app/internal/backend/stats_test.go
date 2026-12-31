package backend

import (
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

func TestStatisticsView(t *testing.T) {
	now := time.Date(2026, 12, 30, 0, 30, 0, 0, time.Local)
	used := func(model string, out int64) session.Used {
		return session.Used{Models: map[string]session.Tokens{model: {Output: out, Read: 10 * out}}, Messages: 1, Answers: 2, Work: 1000}
	}
	at := PaneRef{Target: "this-mac", Agent: "this-mac"}
	s := &statistics{at: now, all: map[string]agentStats{statsKey(at): {at, StatsProgram{}, []session.Stats{
		{Name: "new", Listed: true, Workspace: "shop", Last: 2, Days: map[string]session.Used{"2026-12-30": used("a", 5), "2026-12-24": used("a", 7), "2026-12-23": used("b", 100)},
			HelperDays: map[string]session.Used{"2026-12-30": used("c", 3)}},
		{Name: "old", Workspace: "shop", Last: 1, Days: map[string]session.Used{"2026-07-01": used("b", 50)}},
	}}}}

	v := s.view(7, "", now)
	if len(v.Bars) != 7 || v.From != "2026-12-24" || v.Bars[0].Day != v.From || v.Bars[6].Day != "2026-12-30" || v.Bars[6].Days != 1 {
		t.Fatalf("7 days: from %s, %+v", v.From, v.Bars)
	}
	if v.Total.Tokens().Output != 15 || v.Helpers.Tokens().Output != 3 || v.Total.Work != 2000 || v.Bars[6].Used.Work != 1000 {
		t.Errorf("a sub-agent's tokens count, its time doesn't: %+v", v.Total)
	}
	if len(v.Sessions) != 1 || v.Sessions[0].Pane.Session != "new" || v.Sessions[0].Output != 15 || v.Sessions[0].Tokens != 165 || v.Sessions[0].Helpers != 33 {
		t.Errorf("sessions: %+v", v.Sessions)
	}
	if len(v.Models) != 3 || v.Models[0] != "b" || v.Models[2] != "c" {
		t.Errorf("the order of models is that of all times: %v", v.Models)
	}

	v = s.view(0, "", now)
	if v.From != "2026-07-01" || v.Bars[0].Day != "2026-06-29" || v.Bars[0].Days != 7 || v.Bars[len(v.Bars)-1].Days != 3 || v.Total.Tokens().Output != 165 || len(v.Sessions) != 2 {
		t.Errorf("all, by week from Monday: %s, %+v, %d", v.From, v.Bars[0], v.Total.Tokens().Output)
	}
	var sum int64
	for _, b := range v.Bars {
		sum += b.Used.Tokens().Output
	}
	if sum != 165 {
		t.Errorf("the bars have %d", sum)
	}
	if v = s.view(1, "", now); len(v.Bars) != 1 || v.Total.Tokens().Output != 8 {
		t.Errorf("today: %+v", v)
	}
	if v = (&statistics{}).view(30, "", now); v.At != 0 || v.Sessions == nil || len(v.Bars) != 30 {
		t.Errorf("nothing read yet: %+v", v)
	}
}

func TestSessionStatistics(t *testing.T) {
	at := PaneRef{Target: "this-mac", Agent: "this-mac", Session: "new"}
	today := time.Now().Format(time.DateOnly)
	b := &Backend{}
	b.stats = statistics{at: time.Now(), all: map[string]agentStats{statsKey(at): {at, StatsProgram{}, []session.Stats{
		{Name: "new", Helpers: 9}, // another one, no longer listed, was called the same
		{Name: "new", Listed: true, Helpers: 1, Days: map[string]session.Used{today: {Messages: 1}, "2020-01-01": {Messages: 2}}, HelperDays: map[string]session.Used{today: {Answers: 4}}},
	}}}}
	if v := b.SessionStatistics(at); !v.Known || v.Today.Messages != 1 || v.All.Messages != 3 || v.Helpers.Answers != 4 || v.HelperCount != 1 {
		t.Errorf("%+v", v)
	}
	at.Session = "other"
	if v := b.SessionStatistics(at); v.Known {
		t.Errorf("%+v", v)
	}
}
