package backend

import "testing"

func TestAsksOwner(t *testing.T) {
	for text, want := range map[string]bool{
		"Who owns this session?":                                   true,
		"Shalom, who has it right now? This session.":              true,
		"Who's got this session?":                                  true,
		"Is this session owned by Claude Desktop or by Shalom?":    true,
		"Is it owned by Ask Shalom?":                               true,
		"Do you know, is this session in Claude or in Ask Shalom?": true,
		"Does Shalom own this session?":                            true,
		// Work, that also speaks of it.
		"I want an indicator that shows whether this session is owned by Claude Desktop or by Ask Shalom.": false,
		"Is this session owned by Shalom? If not, add a button that takes it over and test that too.":      false,
		"Who wrote this function?":                      false,
		"Is this in line with the Claude docs we read?": false,
		"Is it with the owner in the table?":            false,
		"Does Claude have a hook for this?":             false,
		"Add who owns the session to the list.":         false,
		"Who has access to this bucket?":                false,
		"Who owns the domain that this cluster uses?":   false,
	} {
		if asksOwner(text) != want {
			t.Errorf("%q: %v", text, !want)
		}
	}
}
