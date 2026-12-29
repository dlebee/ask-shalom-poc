package session

import (
	"regexp"
	"strings"
)

// Fence is what a session wants to do, all of it, after the words of its question. The app shows it as code.
func Fence(kind, what string) string { return "\n\n```" + kind + "\n" + what + "\n```" }

var fence = regexp.MustCompile("(?s)^([^\n]*)\n\n```(?:sh|json|md)\n(.*)\n```$")

// Aloud is a question as it is said. A script isn't read out: what it is for is, and that it is on the screen.
func Aloud(ask string) string {
	if m := fence.FindStringSubmatch(ask); m != nil {
		if ask = m[1] + " " + m[2]; len(m[2]) > 60 || strings.Contains(m[2], "\n") {
			ask = m[1] + " All of it is on your screen."
		}
	}
	return strings.ReplaceAll(ask, " · ", ". ")
}
