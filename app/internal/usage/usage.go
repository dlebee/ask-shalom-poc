// Package usage tells how much of the user's plans is used. It asks the programs they are signed in to, Claude Code and Codex,
// which answer that without a model; it never sees a sign-in.
package usage

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/signin"
	"github.com/dlebee/ask-shalom-poc/shalom/cli"
)

// Account is one plan.
type Account struct {
	Name   string  `json:"name"`
	Plan   string  `json:"plan,omitempty"`
	Limits []Limit `json:"limits"`
	Error  string  `json:"error,omitempty"`
	// SignIn: its program is here, and not signed in.
	SignIn bool `json:"signIn,omitempty"`
	// Add: it is signed in, and its sessions aren't shown here yet.
	Add bool `json:"add,omitempty"`
}

// Limit is a part of the plan that fills up until it starts anew.
type Limit struct {
	Name    string  `json:"name"`
	Percent float64 `json:"percent"` // used
	Resets  int64   `json:"resets"`  // ms; 0: not known
}

// Read asks all programs that are there, at the same time.
func Read(ctx context.Context) []Account {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	readers := []struct {
		name, program string
		args, says    []string
		parse         func([]byte) (Account, bool)
	}{
		{"Claude", "claude", []string{"-p", "--no-session-persistence", "--strict-mcp-config", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose"}, []string{
			`{"type":"control_request","request_id":"start","request":{"subtype":"initialize"}}`,
			`{"type":"control_request","request_id":"usage","request":{"subtype":"get_usage"}}`}, claude},
		{"ChatGPT", "codex", []string{"app-server"}, []string{
			`{"id":1,"method":"initialize","params":{"clientInfo":{"name":"ask-shalom","title":"Ask Shalom","version":"0.1"}}}`,
			`{"method":"initialized"}`, `{"id":2,"method":"account/rateLimits/read"}`}, codex},
	}
	all := make([]*Account, len(readers)+1)
	var wg sync.WaitGroup
	if bin := signin.GrokHere(); bin != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a := grok(ctx, bin)
			all[len(readers)] = &a
		}()
	}
	for i, r := range readers {
		bin, err := cli.Find(r.program)
		if err != nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			a, err := ask(ctx, bin, r.args, r.says, r.parse)
			if err != nil {
				a = Account{Error: err.Error()}
			}
			if a.Name = r.name; a.Limits == nil {
				a.Limits = []Limit{}
			}
			all[i] = &a
		}()
	}
	wg.Wait()
	out := []Account{}
	for _, a := range all {
		if a != nil {
			out = append(out, *a)
		}
	}
	return out
}

// Grok is what its account is called here.
const Grok = "Grok Build"

func grok(ctx context.Context, bin string) Account {
	cmd := exec.CommandContext(ctx, bin, "usage", "--json")
	cmd.Dir, cmd.WaitDelay = os.TempDir(), time.Second
	cmd.Env = append(os.Environ(), "GROK_REMOTE_CONTROL=0", "NO_OPEN_BROWSER=1")
	var said bytes.Buffer
	cmd.Stderr = &said
	out, err := cmd.Output()
	return grokSays(out, said.String(), err)
}

// grokSays reads its answer: one share of a plan's month or week.
func grokSays(out []byte, problem string, err error) Account {
	a := Account{Name: Grok, Limits: []Limit{}}
	var u struct {
		Plan        string    `json:"plan"`
		Period      string    `json:"period"`
		UsedPercent *float64  `json:"usedPercent"`
		ResetsAt    time.Time `json:"resetsAt"`
	}
	switch {
	case strings.Contains(strings.ToLower(problem), "not signed in"):
		a.SignIn = true
	case err != nil:
		a.Error = "it can't tell its usage now"
	case json.Unmarshal(out, &u) != nil || u.UsedPercent == nil:
		a.Error = "signed in, but Ask Shalom doesn't understand its usage"
	default:
		name := map[string]string{"monthly": "Month", "weekly": "Week", "daily": "Day"}[u.Period]
		if name == "" {
			name = "Plan"
		}
		l := Limit{Name: name, Percent: math.Round(*u.UsedPercent)}
		if !u.ResetsAt.IsZero() {
			l.Resets = u.ResetsAt.UnixMilli()
		}
		a.Plan, a.Limits = u.Plan, append(a.Limits, l)
	}
	return a
}

// ask writes the lines to a program and reads its lines until parse knows one.
func ask(ctx context.Context, bin string, args, says []string, parse func([]byte) (Account, bool)) (Account, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	dir, err := os.MkdirTemp("", "ask-shalom-usage-") // empty: it sees no project
	if err != nil {
		return Account{}, err
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir, cmd.WaitDelay = dir, time.Second
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "CLAUDE") || strings.HasPrefix(e, "CLAUDE_CONFIG_DIR=") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Env = append(cmd.Env, "ASK_SHALOM_INSIDE=1")
	in, err := cmd.StdinPipe()
	if err != nil {
		return Account{}, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return Account{}, err
	}
	if err := cmd.Start(); err != nil {
		return Account{}, err
	}
	defer func() { stop(); _ = cmd.Wait() }()
	if _, err := in.Write([]byte(strings.Join(says, "\n") + "\n")); err != nil {
		return Account{}, errors.New("it didn't answer")
	}
	s := bufio.NewScanner(out)
	s.Buffer(nil, 16<<20)
	for s.Scan() {
		if a, ok := parse(s.Bytes()); ok {
			if a.Error != "" {
				return a, errors.New(a.Error)
			}
			return a, nil
		}
	}
	return Account{}, errors.New("it didn't answer")
}

func claude(line []byte) (Account, bool) {
	var l struct {
		Type     string
		Response struct {
			ID       string `json:"request_id"`
			Error    string
			Response struct {
				Plan   string `json:"subscription_type"`
				Limits struct {
					Limits []struct {
						Kind    string
						Percent float64
						Resets  string `json:"resets_at"`
						Scope   *struct {
							Model *struct {
								Name string `json:"display_name"`
							}
						}
					}
				} `json:"rate_limits"`
			}
		}
	}
	if json.Unmarshal(line, &l) != nil || l.Type != "control_response" || l.Response.ID != "usage" {
		return Account{}, false
	}
	r := l.Response
	if r.Error != "" {
		return Account{Error: "update Claude Code to see it"}, true
	}
	a := Account{Plan: title(r.Response.Plan)}
	for _, x := range r.Response.Limits.Limits {
		n := map[string]string{"session": "5 hours", "weekly_all": "Week", "weekly_scoped": "Week"}[x.Kind]
		if n == "" {
			n = title(strings.ReplaceAll(x.Kind, "_", " "))
		}
		if x.Scope != nil && x.Scope.Model != nil && x.Scope.Model.Name != "" {
			n += ", " + x.Scope.Model.Name
		}
		lim := Limit{Name: n, Percent: x.Percent}
		if t, err := time.Parse(time.RFC3339, x.Resets); err == nil {
			lim.Resets = t.UnixMilli()
		}
		a.Limits = append(a.Limits, lim)
	}
	if len(a.Limits) == 0 {
		a.Error = "no plan limits: not signed in with a plan, or it doesn't say"
	}
	return a, true
}

func codex(line []byte) (Account, bool) {
	type window struct {
		Used    float64 `json:"usedPercent"`
		Minutes int     `json:"windowDurationMins"`
		Resets  int64   `json:"resetsAt"`
	}
	var l struct {
		ID     int
		Error  *struct{ Message string }
		Result struct {
			Limits struct {
				First  *window `json:"primary"`
				Second *window `json:"secondary"`
				Plan   string  `json:"planType"`
			} `json:"rateLimits"`
		}
	}
	if json.Unmarshal(line, &l) != nil || l.ID != 2 {
		return Account{}, false
	}
	if l.Error != nil {
		return Account{Error: "not signed in to Codex with ChatGPT"}, true
	}
	a := Account{Plan: title(l.Result.Limits.Plan)}
	for _, w := range []*window{l.Result.Limits.First, l.Result.Limits.Second} {
		if w != nil {
			a.Limits = append(a.Limits, Limit{Name: long(w.Minutes), Percent: w.Used, Resets: w.Resets * 1000})
		}
	}
	return a, true
}

func long(minutes int) string {
	switch d := time.Duration(minutes) * time.Minute; {
	case d == 7*24*time.Hour:
		return "Week"
	case d >= 48*time.Hour:
		return strconv.Itoa(int(d.Hours()/24)) + " days"
	default:
		return strconv.Itoa(int(d.Hours())) + " hours"
	}
}

func title(s string) string {
	switch s {
	case "":
		return ""
	case "prolite":
		return "Pro Lite"
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
