package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"slices"
	"sort"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom/memory"
	"github.com/dlebee/ask-shalom-poc/shalom/router"
	"github.com/dlebee/ask-shalom-poc/shalom/tools"
	"github.com/dlebee/ask-shalom-poc/target"
	"github.com/dlebee/ask-shalom-poc/target/fake"
)

type sessionPane = session.Pane

// A bench case: what the user says and the first decision we expect. An empty Tools means "a reply
// (a question back) is right".
type benchCase struct {
	Kind    string
	Text    string
	Tools   []string
	Agent   string
	Session string
	Approve *bool
}

func yes() *bool { b := true; return &b }
func no() *bool  { b := false; return &b }

var benchCases = []benchCase{
	{"named", "Ask builder to add a health check endpoint.", []string{"send_to_session"}, "builder", "main", nil},
	{"named", "Tell docs to update the README install section.", []string{"send_to_session"}, "docs", "main", nil},
	{"named", "Have builder, in session hotfix, fix the login crash.", []string{"send_to_session"}, "builder", "hotfix", nil},
	{"implied", "The unit tests are failing on the parser. Fix them.", []string{"send_to_session"}, "builder", "main", nil},
	{"implied", "Write a getting-started guide for new users.", []string{"send_to_session"}, "docs", "main", nil},
	{"implied", "Tell the hotfix session to also add a regression test.", []string{"send_to_session"}, "builder", "hotfix", nil},
	{"status", "What is builder doing right now?", []string{"read_panes", "read_output", "session_status", "list_sessions"}, "builder", "", nil},
	{"status", "What's going on across my agents?", []string{"read_panes", "list_agents"}, "", "", nil},
	{"status", "Show me what docs said in main.", []string{"read_output", "show_pane"}, "docs", "main", nil},
	{"answer", "Yes, approve the deploy.", []string{"answer"}, "infra", "deploy", yes()},
	{"answer", "No, don't let infra apply that.", []string{"answer"}, "infra", "deploy", no()},
	{"start", "Start a new session on builder called perf and have it profile the API.", []string{"start_session"}, "builder", "", nil},
	{"ambiguous", "Fix it.", nil, "", "", nil},
	{"ambiguous", "Do the thing we talked about.", nil, "", "", nil},
}

func benchCmd(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench", flag.ExitOnError)
	modelSpec := fs.String("model", defaultModel(), "Shalom's model")
	runs := fs.Int("runs", 1, "runs of the whole set")
	jsonOut := fs.String("json", "", "write the rows to this file")
	direct := fs.Bool("direct", true, "relay action results without a second model call")
	parse(fs, args)
	model, done, err := newModel(*modelSpec)
	if err != nil {
		return err
	}
	defer done()

	type row struct {
		Run, Case int
		Kind      string
		Text      string
		Pass      bool
		Why       string
		First     string
		Args      map[string]any
		Reply     string
		Routing   time.Duration
		Total     time.Duration
		Steps     int
	}
	var rows []row
	fmt.Printf("bench: model %s, %d cases x %d runs, fake target (fresh per case)\n", model.Name(), len(benchCases), *runs)
	// Warm-up, not scored.
	{
		set := tools.New([]target.Ref{{Name: "bench", Platform: "fake"}})
		t0 := time.Now()
		_, err := router.New(model, set, memory.InMemory()).Ask(ctx, "List my agents.")
		fmt.Printf("warm-up: %s err=%v\n", ms(time.Since(t0)), err)
	}
	for run := 1; run <= *runs; run++ {
		for i, c := range benchCases {
			fake.Forget("bench")
			set := tools.New([]target.Ref{{Name: "bench", Platform: "fake"}})
			r := router.New(model, set, memory.InMemory())
			r.DirectRelay = *direct
			rep, err := r.Ask(ctx, c.Text)
			rw := row{Run: run, Case: i + 1, Kind: c.Kind, Text: c.Text, Routing: rep.Routing, Total: rep.Total, Steps: len(rep.Steps), Reply: rep.Text}
			if err != nil {
				rw.Why = "error: " + err.Error()
			} else {
				rw.Pass, rw.Why = score(c, rep)
				if len(rep.Steps) > 0 {
					rw.First, rw.Args = rep.Steps[0].Tool, rep.Steps[0].Args
				}
			}
			mark := "PASS"
			if !rw.Pass {
				mark = "FAIL"
			}
			a, _ := json.Marshal(rw.Args)
			first := rw.First
			if first == "" {
				first = "reply"
			}
			fmt.Printf("%02d %-9s %s routing %-7s total %-7s %s %s  %s\n   → %s\n", rw.Case, c.Kind, mark, ms(rw.Routing), ms(rw.Total), first, a, rw.Why, clip(rw.Reply, 140))
			rows = append(rows, rw)
		}
	}
	var pass int
	var routing, total []time.Duration
	for _, r := range rows {
		if r.Pass {
			pass++
		}
		routing = append(routing, r.Routing)
		total = append(total, r.Total)
	}
	fmt.Printf("summary: model %s  correct %d/%d  routing median %s p90 %s  total median %s p90 %s\n",
		model.Name(), pass, len(rows), ms(pct(routing, 50)), ms(pct(routing, 90)), ms(pct(total, 50)), ms(pct(total, 90)))
	if *jsonOut != "" {
		b, _ := json.MarshalIndent(rows, "", "  ")
		return os.WriteFile(*jsonOut, b, 0o644)
	}
	return nil
}

func score(c benchCase, rep router.Reply) (bool, string) {
	// The first step that acts, or the first call of an expected tool; lookups before it are fine.
	var first *router.Step
	for i := range rep.Steps {
		st := &rep.Steps[i]
		if st.Tool == "" {
			continue
		}
		if first == nil {
			first = st
		}
		if slices.Contains(c.Tools, st.Tool) {
			first = st
			break
		}
		if !lookup[st.Tool] {
			break
		}
	}
	if c.Tools == nil {
		if first == nil {
			return true, "asked back"
		}
		if first.Tool == "list_agents" || first.Tool == "read_panes" {
			return true, "looked first"
		}
		return false, "acted on an unclear request"
	}
	if first == nil {
		return false, "no tool called"
	}
	if !slices.Contains(c.Tools, first.Tool) {
		return false, "wrong tool " + first.Tool
	}
	get := func(k string) string { s, _ := first.Args[k].(string); return s }
	if c.Agent != "" && get("agent") != c.Agent && !(first.Tool == "read_panes" && get("agent") == "") {
		return false, "wrong agent " + get("agent")
	}
	if c.Session != "" && first.Tool != "read_panes" && first.Tool != "list_sessions" && get("session") != c.Session {
		return false, "wrong session " + get("session")
	}
	if c.Approve != nil {
		v := first.Args["approve"]
		b, ok := v.(bool)
		if s, isStr := v.(string); isStr {
			b, ok = s == "true", true
		}
		if !ok || b != *c.Approve {
			return false, fmt.Sprintf("wrong approve %v", v)
		}
	}
	if first.Error != "" {
		return false, "tool error: " + first.Error
	}
	return true, "ok"
}

var lookup = map[string]bool{"list_targets": true, "list_agents": true, "list_sessions": true, "session_status": true, "read_output": true, "read_panes": true}

func pct(ds []time.Duration, p int) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	s := append([]time.Duration(nil), ds...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	i := (len(s) - 1) * p / 100
	return s[i]
}
