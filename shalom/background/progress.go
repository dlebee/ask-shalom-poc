package background

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
)

// Progress is what a session at work is doing and, where that can be told, how much of it is done.
type Progress struct {
	Text  string `json:"text"`
	Done  int    `json:"done,omitempty"`
	Total int    `json:"total,omitempty"` // 0: nobody said; 100 with Percent
	// Percent: it is said in percent and not counted.
	Percent bool `json:"percent,omitempty"`
}

const following = `You watch a coding agent at work and tell its user how far it is. You get what USER asked for, then what the agent said, used and printed since, the newest last.
text: what it is doing for USER right now, in 2 to 7 words, in the language of USER. Name the thing it works on, not the tool.
done and total: how many items are finished out of how many, copied from the newest count in what you got, like "17/540", "17 of 540" or "45%" (done 45, total 100). Never count or estimate yourself. When no such count is there: 0 and 0. Dates, versions, sizes, line numbers and the page of a file are no counts.

Example: "USER: migrate all users\nPRINTED: migrated 17/540\nmigrated 18/540"
{"text":"Migrating the users","done":18,"total":540}
Example: "USER: why is the login slow?\nUSED: Read: src/auth/login.ts"
{"text":"Reading the login code","done":0,"total":0}`

// Follow reads what a session did since its user last spoke. A plan it made counts where nothing else is counted.
func Follow(ctx context.Context, m shalom.Model, c session.Chat) (Progress, error) {
	talk := sinceYou(c)
	if talk == "" {
		return Progress{}, nil
	}
	var out Progress
	number := map[string]any{"type": "integer"}
	err := ask(ctx, m, following, "<session>\n"+talk+"\n</session>", map[string]any{"text": map[string]any{"type": "string"}, "done": number, "total": number}, &out)
	if err != nil {
		return Progress{}, err
	}
	out.Text = start(strings.Join(strings.Fields(out.Text), " "), 60)
	out.Percent = false
	switch {
	case out.Total == 100 && percent(talk, out.Done):
		out.Percent = true
	case out.Total < 2 || out.Done < 0 || out.Done > out.Total || !counted(talk, out.Done, out.Total): // made up, or missed
		out.Done, out.Total, out.Percent = plainly(c.Printed)
	}
	if p := c.Plan; p != nil && p.Total > 1 && (out.Total == 0 || out.Done == out.Total && p.Done < p.Total) { // one step may be all done
		out.Done, out.Total, out.Percent = p.Done, p.Total, false
	}
	return out, nil
}

// sinceYou is what the user asked for last and the newest of what came after.
func sinceYou(c session.Chat) string {
	said, at := c.Messages, -1
	for i := len(said) - 1; i >= 0 && at < 0; i-- {
		if said[i].Role == session.RoleYou {
			at = i
		}
	}
	if at < 0 && len(said) == 0 {
		return ""
	}
	var b strings.Builder
	if at >= 0 {
		fmt.Fprintf(&b, "USER: %s\n", end(said[at].Text, 500))
	}
	since := said[at+1:]
	for _, m := range since[max(0, len(since)-14):] {
		switch m.Role {
		case session.RoleAgent:
			fmt.Fprintf(&b, "SAID: %s\n", end(m.Text, 500))
		case session.RoleTool:
			fmt.Fprintf(&b, "USED: %s\n", start(m.Text, 160))
		}
	}
	if p := c.Plan; p != nil && p.Now != "" {
		fmt.Fprintf(&b, "STEP OF ITS PLAN: %s\n", start(p.Now, 160))
	}
	if c.Printed != "" {
		fmt.Fprintf(&b, "PRINTED: %s\n", end(c.Printed, 1200))
	}
	return strings.TrimSpace(b.String())
}

var comma = regexp.MustCompile(`(\d)[,'’](\d{3})\b`)

// counted: both numbers are there, close to each other.
func counted(talk string, done, total int) bool {
	talk = comma.ReplaceAllString(comma.ReplaceAllString(talk, "$1$2"), "$1$2")
	near := func(a, b int) bool {
		ok, _ := regexp.MatchString(`(?:^|[^\d.])`+strconv.Itoa(a)+`(?:[^\d.\n][^\d\n]{0,40})`+strconv.Itoa(b)+`(?:[^\d]|$)`, talk)
		return ok
	}
	return near(done, total) || near(total, done)
}

func percent(talk string, n int) bool {
	ok, _ := regexp.MatchString(`(?:^|[^\d.])`+strconv.Itoa(n)+`(?:\.\d+)? ?%`, talk)
	return ok
}

var (
	bracket = regexp.MustCompile(`[\[(](\d{1,7})/(\d{1,7})[\])]`)
	sofar   = regexp.MustCompile(`(?i)\b(\d{1,3})(?:\.\d+)? ?%(?: ?\||[ :]*(?:done|complete|finished))`)
)

// plainly is the last count that programs print in one of the usual ways: "[4/11]", "45% done", "45%|".
func plainly(printed string) (done, total int, inPercent bool) {
	if all := bracket.FindAllStringSubmatch(printed, -1); len(all) > 0 {
		m := all[len(all)-1]
		done, _ = strconv.Atoi(m[1])
		if total, _ = strconv.Atoi(m[2]); total > 1 && done <= total {
			return done, total, false
		}
	}
	if all := sofar.FindAllStringSubmatch(printed, -1); len(all) > 0 {
		if done, _ = strconv.Atoi(all[len(all)-1][1]); done <= 100 {
			return done, 100, true
		}
	}
	return 0, 0, false
}
