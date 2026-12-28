package backend

import (
	"context"
	"regexp"
	"strings"
)

// lastAnswer is what an agent said at the end of its last turn, "" when it said nothing.
//
// This is the one place that knows where answers come from. Today that is the session's screen; the
// session chat (GET /v1/sessions/{name}/chat, SessionClient.Chat) replaces the body with: the text
// of the agent's messages after the last one of yours.
func (b *Backend) lastAnswer(ctx context.Context, p PaneRef) string {
	sc, err := b.sessions(p)
	if err != nil {
		return ""
	}
	defer sc.Close()
	o, err := sc.Output(ctx, p.Session, 200)
	if err != nil {
		return ""
	}
	return answerOnScreen(o.Lines)
}

var (
	// A tool call or a status line of Claude Code or Grok Build, a shell prompt, a box or a key help line.
	screenNoise = regexp.MustCompile(`^(◆|⏺ \w+\(|⎿|✻|[$>?] |=== |--- |[│┃╭╮╰╯─]|Worked for |.*(Ctrl\+|Shift\+Tab|esc to |\[unified\]))`)
	screenClock = regexp.MustCompile(`\s{3,}\d{1,2}:\d{2} [AP]M$`)
)

// answerOnScreen is the last run of prose on a screen that holds nothing else but noise after it.
func answerOnScreen(lines []string) string {
	var out []string
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(screenClock.ReplaceAllString(lines[i], ""))
		if screenNoise.MatchString(l) || strings.HasPrefix(l, "❯") {
			if len(out) > 0 {
				break
			}
			continue
		}
		if l != "" {
			out = append([]string{strings.TrimLeft(l, "⏺✓● ")}, out...)
		}
	}
	return strings.Join(out, "\n")
}

var (
	fence    = regexp.MustCompile("(?s)```.*?(```|$)")
	mdLink   = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	url      = regexp.MustCompile(`https?://\S+`)
	mdLine   = regexp.MustCompile(`(?m)^\s*(#{1,6}|[-*•]|\d+\.|>)\s+`)
	mdMark   = regexp.MustCompile("\\*\\*|__|`")
	tableRow = regexp.MustCompile(`(?m)^\s*\|.*\|\s*$`)
	blank    = regexp.MustCompile(`\s*\n\s*`)
)

// plain is text as a person would read it out: no code, tables, links or markup.
func plain(s string) string {
	s = fence.ReplaceAllString(s, "\n")
	s = tableRow.ReplaceAllString(s, "")
	s = mdLink.ReplaceAllString(s, "$1")
	s = url.ReplaceAllString(s, "a link")
	s = mdLine.ReplaceAllString(s, "")
	s = mdMark.ReplaceAllString(s, "")
	return strings.TrimSpace(blank.ReplaceAllString(s, "\n"))
}

// spokenLen is about 20 seconds of speech.
const spokenLen = 320

// spoken is the start of an answer, short enough to listen to; the rest stays on the screen.
func spoken(s string) string {
	s = plain(s)
	if len(s) <= spokenLen {
		return s
	}
	cut := s[:spokenLen]
	i := max(strings.LastIndex(cut, ". "), strings.LastIndex(cut, "\n"), strings.LastIndex(cut, "? "), strings.LastIndex(cut, "! "))
	if i < 60 {
		if i = strings.LastIndex(cut, " "); i < 0 {
			i = 0
		}
		return cut[:i] + ". The rest is on your screen."
	}
	return strings.TrimSpace(cut[:i+1]) + " The rest is on your screen."
}
