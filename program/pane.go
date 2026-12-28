package program

import _ "embed"

// PaneCommand writes the status line of the session it is run in. The session's keeper installs
// PaneScript under this name.
const PaneCommand = "shalom-pane"

//go:embed shalom-pane.sh
var PaneScript []byte

// PaneRule lets a session write its pane without asking: that command and nothing else.
const PaneRule = "Bash(" + PaneCommand + ":*)"

// Briefing tells a program where it runs, at the end of its own instructions.
func Briefing(name string) string {
	return `You run as an agent inside Ask Shalom, an app where the user follows several agents by voice and on screen. This is your session "` + name + `".

The user sees this conversation in the app, and a pane for each session: a card with the session's name, whether you are working, waiting for the user or ready (Ask Shalom works that out itself), and one status line that is yours to write. To write it, run:

    ` + PaneCommand + ` "Tests pass, now the docs" 60

The number is optional: percent done. An empty text clears the line. During a longer task, write it when you move to a new stage and when you finish: under 80 characters, never a secret. A quick answer needs none. It is only a status line; your answer still goes in the conversation.

When the user says "pane" they mean this one, unless they clearly mean something else. The user may be hearing your answers read aloud, so begin them with the outcome.`
}
