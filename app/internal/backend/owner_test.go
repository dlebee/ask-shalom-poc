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

func TestAsksManage(t *testing.T) {
	for text, want := range map[string]string{
		"Take over this session.":                         "take_over",
		"Shalom, can you take this session over, please?": "take_over",
		"Take it over from Claude":                        "take_over",
		"I want to take over all the sessions.":           "take_over all",
		"I want to own all the sessions":                  "take_over all",
		"Give this session back to Claude Desktop.":       "give_back",
		"Give it back to Claude":                          "give_back",
		"Give all the sessions back":                      "give_back all",
		"I'm done with this session for now.":             "done",
		"Mark this session as done":                       "done",
		"Archive this session, please.":                   "archive",
		"Rename this session to Blue Header.":             "rename Blue Header",
		"Can you call this session “Checkout, part 2”":    "rename Checkout, part 2",
		// Work for the session.
		"Rename this session variable to currentUser":                                      "",
		"Rename this function to load":                                                     "",
		"Call this session API from the settings page and show what comes back in a table": "",
		"Take over this session button should be bigger":                                   "",
		"Take it over from where you stopped":                                              "",
		"Take this over":                                                                   "",
		"Give it back to the user as JSON":                                                 "",
		"I'm done with this function, delete it":                                           "",
		"Archive this session log to the backup folder":                                    "",
		"I want to be able to take over all the sessions by voice":                         "",
		"Don't archive this session":                                                       "",
	} {
		act, all, title := asksManage(text)
		if title != "" {
			act += " " + title
		}
		if all {
			act += " all"
		}
		if act != want {
			t.Errorf("%q: %q", text, act)
		}
	}
}
