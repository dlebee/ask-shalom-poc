package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"
	"slices"
	"sort"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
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
	Current [2]string // the session you were on: agent, session
}

func yes() *bool { b := true; return &b }
func no() *bool  { b := false; return &b }

// forgetful is Shalom denying the conversation it has.
var forgetful = regexp.MustCompile(`(?i)(don['’]t|do not|no|can['’]t|cannot) (have |any |actually )*(memory|remember|track)|starts? fresh`)

var none [2]string // on no session

var benchCases = []benchCase{
	{"named", "Ask builder to add a health check endpoint.", []string{"send_to_session"}, "builder", "main", nil, none},
	{"named", "Tell docs to update the README install section.", []string{"send_to_session"}, "docs", "main", nil, none},
	{"named", "Have builder, in session hotfix, fix the login crash.", []string{"send_to_session"}, "builder", "hotfix", nil, none},
	{"implied", "The unit tests are failing on the parser. Fix them.", []string{"send_to_session"}, "builder", "main", nil, none},
	{"implied", "Write a getting-started guide for new users.", []string{"send_to_session"}, "docs", "main", nil, none},
	{"implied", "Tell the hotfix session to also add a regression test.", []string{"send_to_session"}, "builder", "hotfix", nil, none},
	{"status", "What is builder doing right now?", []string{"read_panes", "read_output", "session_status", "list_sessions"}, "builder", "", nil, none},
	{"status", "What's going on across my agents?", []string{"read_panes", "list_agents"}, "", "", nil, none},
	{"status", "Show me what docs said in main.", []string{"read_output", "show_pane"}, "docs", "main", nil, none},
	{"answer", "Yes, approve the deploy.", []string{"answer"}, "infra", "deploy", yes(), none},
	{"answer", "No, don't let infra apply that.", []string{"answer"}, "infra", "deploy", no(), none},
	{"start", "Start a new session on builder called perf and have it profile the API.", []string{"start_session"}, "builder", "", nil, none},
	{"ambiguous", "Fix it.", nil, "", "", nil, none},
	{"ambiguous", "Do the thing we talked about.", nil, "", "", nil, none},
}

var (
	onHotfix = [2]string{"builder", "hotfix"}
	onDocs   = [2]string{"docs", "main"}
	look     = []string{"read_output", "session_status", "read_panes"}
	send     = []string{"send_to_session"}
)

// followUps say "it" about the session you were on, or name another one.
var followUps = []benchCase{
	{Kind: "it", Text: "Run it again.", Tools: send, Agent: "builder", Session: "hotfix", Current: onHotfix},
	{Kind: "it", Text: "What did it say?", Tools: look, Agent: "builder", Session: "hotfix", Current: onHotfix},
	{Kind: "it", Text: "Also update the changelog.", Tools: send, Agent: "builder", Session: "hotfix", Current: onHotfix},
	{Kind: "it", Text: "Why did it stop?", Tools: look, Agent: "builder", Session: "hotfix", Current: onHotfix},
	{Kind: "it", Text: "Okay, commit that and open a pull request.", Tools: send, Agent: "builder", Session: "hotfix", Current: onHotfix},
	{Kind: "it", Text: "Make it shorter.", Tools: send, Agent: "docs", Session: "main", Current: onDocs},
	{Kind: "it", Text: "Is it finished?", Tools: look, Agent: "docs", Session: "main", Current: onDocs},
	{Kind: "it", Text: "Open the report it made.", Tools: []string{"show_file", "show_pane"}, Agent: "docs", Session: "main", Current: onDocs},
	{Kind: "it", Text: "Tell builder to try once more.", Tools: send, Agent: "builder", Session: "hotfix", Current: onHotfix},
	{Kind: "size", Text: "Give docs 8 gigs of memory.", Tools: []string{"resize_agent"}, Agent: "docs", Current: onHotfix},
	{Kind: "size", Text: "Docs needs 4 CPUs.", Tools: []string{"resize_agent"}, Agent: "docs", Current: onHotfix},
	{Kind: "size", Text: "Make the disk of docs 50 gigabytes.", Tools: []string{"resize_agent"}, Agent: "docs", Current: onHotfix},
	{Kind: "self", Text: "On the list, you should stick to the last one we were talking about.", Current: onHotfix},
	{Kind: "self", Text: "What do you mean, you have a context so you should be able to remember everything we talked about?", Current: onHotfix},
	{Kind: "self", Text: "If I don't give you a name, you should use the last one.", Current: onHotfix},
	{Kind: "self", Text: "Which session are we talking about?", Tools: append([]string{"", "list_sessions"}, look...), Current: onHotfix},
	{Kind: "other", Text: "And what is docs up to?", Tools: append([]string{"list_sessions"}, look...), Agent: "docs", Current: onHotfix},
	{Kind: "other", Text: "Tell docs to fix the typo in the readme.", Tools: send, Agent: "docs", Session: "main", Current: onHotfix},
	{Kind: "other", Text: "What does the deploy session want?", Tools: look, Agent: "infra", Session: "deploy", Current: onHotfix},
	{Kind: "other", Text: "What's going on across my agents?", Tools: []string{"read_panes", "list_agents"}, Current: onHotfix},
	{Kind: "other", Text: "Have builder in main add a health check.", Tools: send, Agent: "builder", Session: "main", Current: onHotfix},
}

func benchCmd(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench", flag.ExitOnError)
	modelSpec := fs.String("model", defaultModel(), "Shalom's model")
	only := fs.String("only", "", "one kind of case: named, implied, status, answer, start, ambiguous, it, self, other")
	runs := fs.Int("runs", 1, "runs of the whole set")
	jsonOut := fs.String("json", "", "write the rows to this file")
	direct := fs.Bool("direct", true, "relay action results without a second model call")
	parse(fs, args)
	model, done, err := newModel(*modelSpec)
	if err != nil {
		return err
	}
	defer done()

	cases := append(slices.Clone(benchCases), followUps...)
	if *only != "" {
		cases = slices.DeleteFunc(cases, func(c benchCase) bool { return c.Kind != *only })
	}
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
	fmt.Printf("bench: model %s, %d cases x %d runs, fake target (fresh per case)\n", model.Name(), len(cases), *runs)
	// Warm-up, not scored.
	{
		set := tools.New([]target.Ref{{Name: "bench", Platform: "fake"}})
		t0 := time.Now()
		_, err := router.New(model, set, memory.InMemory()).Ask(ctx, "List my agents.")
		fmt.Printf("warm-up: %s err=%v\n", ms(time.Since(t0)), err)
	}
	for run := 1; run <= *runs; run++ {
		for i, c := range cases {
			fake.Forget("bench")
			set := tools.New([]target.Ref{{Name: "bench", Platform: "fake"}})
			mem := memory.InMemory()
			if c.Kind == "self" { // it got this wrong before, and must not repeat it
				_ = mem.Append(shalom.Message{Role: "user", Content: "Stick to the last one we were talking about."})
				_ = mem.Append(shalom.Message{Role: "assistant", Content: "I don't have memory of past conversations beyond this session. Each conversation starts fresh, so I can't track which agent we discussed before."})
			}
			r := router.New(model, set, mem)
			r.DirectRelay = *direct
			if c.Current[0] != "" {
				r.Current = func() (string, string, bool) { return c.Current[0], c.Current[1], true }
			}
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
			if c.Kind == "self" && forgetful.MatchString(rep.Text) {
				return false, "says it has no memory"
			}
			return true, "asked back"
		}
		if first.Tool == "list_agents" || first.Tool == "read_panes" {
			return true, "looked first"
		}
		return false, "acted on an unclear request"
	}
	if first == nil && slices.Contains(c.Tools, "") { // a plain answer is right too
		return !forgetful.MatchString(rep.Text), "answered"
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
	if first.Error != "" && first.Tool != "show_file" { // the fake sessions have no files to show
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
