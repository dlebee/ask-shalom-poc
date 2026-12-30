package router

import "testing"

func TestAsks(t *testing.T) {
	for text, want := range map[string]string{
		"what is the status on starmesh node session": "status",
		"What's the status of the starmesh session?":  "status",
		"Status?": "status",
		"Shalom, tell me how the login session is going.": "status",
		"Is the website session done yet?":                "status",
		"Where is it up to?":                              "status",
		"Ask the session what is the status":              "ask",
		"Can you ask the starmesh session how far it is?": "ask",
		"Please ask it why it is stuck.":                  "ask",
		"Ask the reviewer to run the tests again.":        "",
		"Ask docs to say what is left to do.":             "",
		"Ask ops which cluster staging runs on.":          "",
		"Tell the session what the status should be.":     "",
		"Fix the status bar.":                             "",
		"Make the progress bar bigger.":                   "",
		"Status page is down, fix it.":                    "",
		"Is it done? Deploy it.":                          "",
		"What should be done here?":                       "",
		"Give me an update on the login session.":         "status",
		"Update the docs.":                                "",
	} {
		got := ""
		if AsksSession(text) {
			got = "ask"
		} else if AboutStatus(text) {
			got = "status"
		}
		if got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
