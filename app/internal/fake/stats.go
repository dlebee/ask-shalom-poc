package fake

import (
	"context"
	"github.com/dlebee/ask-shalom-poc/app/internal/backend"
	"math/rand/v2"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local"
)

// Counts: of Claude and ChatGPT on this computer, as in the real one.
func (s *sessions) Counts() bool {
	return s.Starts() && (s.a.a.Metadata.Name == local.Name || s.gpt())
}

func (s *sessions) gpt() bool { return s.a.a.Spec.Program.Kind == "codex" }

func madeCalls() (out []backend.Call) {
	r := rand.New(rand.NewPCG(3, 7))
	for d := 24; d >= 0; d -= 1 + r.IntN(3) {
		at := time.Now().AddDate(0, 0, -d)
		mark := func(p float64) *backend.PlanMark { return &backend.PlanMark{Percent: p, Resets: 1} }
		out = append(out, backend.Call{Start: at.UnixMilli(), Time: int64(2+r.IntN(25)) * 60_000, Before: mark(4), After: mark(float64(4 + r.IntN(2)))})
	}
	return out
}

// Stats are made up: always the same for a day of the year, for the sessions shown and some that are long gone.
func (s *sessions) Stats(ctx context.Context, progress func(done, total int)) ([]session.Stats, error) {
	ss, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	const files = 240
	for i := range files {
		if progress != nil {
			progress(i, files)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
	type made struct {
		name, workspace string
		listed          bool
		from, days      int // how many days ago it began, and how many it was used
		size            int64
	}
	all := []made{
		{"Move the shop to the new server", "storefront", false, 160, 30, 9}, {"Newsletter", "letters", false, 75, 12, 3}, {"Sort the archive", "photos", false, 118, 20, 5},
		{"Weather station", "garden", false, 58, 26, 8}, {"Watering plan", "garden", false, 41, 9, 2}, {"Recipe book", "cookbook", false, 88, 34, 6}, {"Shopping list", "cookbook", false, 20, 6, 1}, {"Birthday card", "home", false, 12, 1, 1},
	}
	models := []string{"claude-opus-5-5", "claude-opus-5-6", "claude-sonnet-5-6", "claude-opus-5-6", "claude-fable-5-2"}
	helper := "claude-haiku-5-5"
	if s.gpt() {
		all, models, helper = nil, []string{"gpt-6-sol"}, "codex-auto-review"
	}
	for i, x := range ss {
		all = append(all, made{x.Name, x.Workspace, true, i * 4, 1 + i*(2+i%3), int64(9 - i%8)})
	}
	now := time.Now()
	var out []session.Stats
	for i, m := range all {
		r := rand.New(rand.NewPCG(uint64(i), 7))
		st := session.Stats{ID: m.name, Name: m.name, Listed: m.listed, Workspace: m.workspace, Path: "/Users/you/" + m.workspace, Days: map[string]session.Used{}, HelperDays: map[string]session.Used{}}
		for d := range m.days {
			at := now.AddDate(0, 0, d-m.from)
			if at.After(now) || d > 0 && r.IntN(4) == 0 {
				continue
			}
			if st.First == 0 {
				st.First = at.UnixMilli()
			}
			st.Last = at.UnixMilli()
			model := models[(i+d/9)%len(models)]
			steps := int64(20+r.IntN(160)) * m.size
			u := session.Used{Messages: 2 + r.IntN(14), Answers: int(steps), Work: steps * int64(9000+r.IntN(9000))}
			u.Spend(model, session.Tokens{Input: steps * 4, Output: steps * int64(500+r.IntN(500)), Written: steps * 3000, Read: steps * 120000})
			for j, t := range []string{"Bash", "Edit", "Read", "Write", "WebSearch", "Agent", "WebFetch", "Skill", "AskUserQuestion", "Monitor"} {
				if n := int(steps) / (2 + 3*j); n > 0 {
					u.Use(t, n)
				}
			}
			st.Days[at.Format(time.DateOnly)] = u
			if i%3 == 0 {
				st.Helpers++
				h := session.Used{Answers: int(steps / 3), Work: steps * 4000}
				h.Spend(helper, session.Tokens{Input: steps, Output: steps * 200, Written: steps * 1000, Read: steps * 20000})
				st.HelperDays[at.Format(time.DateOnly)] = h
			}
		}
		out = append(out, st)
	}
	return out, nil
}
