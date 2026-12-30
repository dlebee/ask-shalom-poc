package router

import (
	"regexp"
	"strings"
)

var (
	lead       = `(?i)^\W*((ok|okay|so|hey|and|now|shalom|please|can you|could you|tell me|let me know|i want to know|do you know|read me|give me|show me)\W+)*`
	statusQ    = regexp.MustCompile(lead + `(what|how|where|is|are|any|an?|the|its|status|progress)\b.*\b(status|progress|updates? (on|from|about)|updates?\W*$|state of|going|coming along|doing|up to|working on|busy with|done|finished|ready|far)\b`)
	statusWord = regexp.MustCompile(lead + `(status|progress|update)(\W*$| (of|on|for|from|about|report)\b)`)
	more       = regexp.MustCompile(`(?i)\?\s*\w|\b(then|should|would|think)\b`) // it wants more than that
	askLead    = regexp.MustCompile(lead + `(ask|check with)\b`)
	question   = regexp.MustCompile(`(?i)\b(what|how|why|where|whether|if|when|which|is|are|for (a|an|the|its))\b`)
	todo       = regexp.MustCompile(`(?i)\bto\b`)
	ofItself   = regexp.MustCompile(`(?i)\b(status|progress|update|doing|going|working on|up to|far|done|finished|left|stuck|waiting|blocked|plan|next|ready|long)\b`)
)

// AboutStatus: the user wants to be told how something stands. That is looked up; nobody is asked.
func AboutStatus(text string) bool {
	return len(strings.Fields(text)) <= 20 && !more.MatchString(text) && (statusQ.MatchString(text) || statusWord.MatchString(text))
}

// AsksSession: the user wants a session itself asked how it stands. "Ask it to ..." is work.
func AsksSession(text string) bool {
	if len(strings.Fields(text)) > 25 || !askLead.MatchString(text) || !ofItself.MatchString(text) {
		return false
	}
	q, t := question.FindStringIndex(text), todo.FindStringIndex(text)
	return q != nil && (t == nil || q[0] < t[0])
}
