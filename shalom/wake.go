package shalom

import (
	"regexp"
	"strings"
)

// The other spellings of Shalom are what speech models make of it.
const its = `(?:sh?[aou]ll?[aou]m|chalom|shalome)\b`

var (
	// among a sentence's first words, where one would call somebody
	wakeFirst = regexp.MustCompile(`(?i)^\W*(?:\w+\W+){0,3}` + its)
	// later on only as a call: what others said just before may be in the same piece
	wakeLater = regexp.MustCompile(`(?i)\b(?:hey|hay|hi|ok|okay|ask)\W+` + its)
	wakeCall  = regexp.MustCompile(`(?i)^\W*(?:(?:hey|hay|hi|ok|okay|ask|so|um|uh|and)\W+)*` + its + `\W*(?:to\s+)?`)
)

// WakeWord: somebody calls Shalom here ("Hey Shalom", "Ask Shalom", "Shalom, …").
func WakeWord(text string) bool { return wakeFirst.MatchString(text) || wakeLater.MatchString(text) }

// AfterWake is what is asked of Shalom in text that calls it, "" when it was only called.
func AfterWake(text string) string {
	if at := wakeLater.FindStringIndex(text); at != nil {
		text = text[at[0]:]
	}
	return strings.TrimSpace(wakeCall.ReplaceAllString(text, ""))
}
