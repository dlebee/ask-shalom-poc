// Package program is the interface for agent programs (Claude Code, Grok Build, …).
// A program knows how to run inside an agent; it never knows which platform the agent is on.
package program

import (
	"strings"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
)

type Program interface {
	Kind() string // the ProgramSpec.Kind value it handles

	// Validate checks this program's options in the spec.
	Validate(spec v1.ProgramSpec) error

	// Image is the container/VM image the agent runs; Install is how the image gets the program,
	// for images built from a base.
	Image(spec v1.ProgramSpec) string
	Install() []string

	// SessionCommand is the command run in a new tmux session; id is a fresh UUID the program must
	// file the conversation under (see Transcript); prompt may be empty.
	SessionCommand(spec v1.ProgramSpec, name, id, prompt string) []string
	// ResumeCommand continues the conversation filed under id; prompt may be empty.
	ResumeCommand(spec v1.ProgramSpec, name, id, prompt string) []string

	// Resumable is a command that exits 0 when ResumeCommand can go on with id; nil: never.
	Resumable(id string) []string

	// Transcript is a command that prints the conversation filed under id, read only, run where the
	// program runs; nil when the program keeps none. ParseTranscript reads what it printed.
	Transcript(id string) []string
	ParseTranscript(out string) []session.Message
	// ContextUse is how full the model's context is, in tokens, from the screen or, where that doesn't
	// say, from the transcript (either may be empty). 0 is not known.
	ContextUse(screen []string, transcript string) (used, max int)

	// Models is a command that prints the models the program can run, read by ParseModels.
	Models() []string
	ParseModels(out string) []session.Model
	// Use puts a pick into the program's options, for a session's command.
	Use(spec v1.ProgramSpec, pick session.ModelPick) v1.ProgramSpec
	// Switch is what to type to change a running session's model, one line after the other. Switched
	// reads the program's latest answer to that off the screen ("": none) and whether it means done.
	Switch(pick session.ModelPick) []string
	Switched(screen []string) (said string, done bool)
	// Settings is a file under the home that switching a session's model also changes for every new
	// session; it is put back. "" when there is none.
	Settings() string
	// ModelOn is the model in use, from the screen or the transcript; "" is not known.
	ModelOn(screen []string, transcript string) string

	// State reads a session's recent screen and says what it's doing, and what it asks if it needs you.
	State(screen []string) (state v1.SessionState, ask string)

	// Answer is the keys (tmux names, space separated) that approve or decline what the screen asks,
	// this once only. An error means it can't be answered with a plain yes or no.
	Answer(screen []string, approve bool) (keys string, err error)

	// Login says how a login made in the app reaches the program.
	Login() LoginDelivery

	// LoginCheck is a command that exits 0 when the program's login is valid. It never refreshes
	// or touches the token.
	LoginCheck() []string

	// RemoteControl turns on the program's remote control (Claude Code Remote Control, a /remote
	// command) for a session when spec.remoteControl is set: the command to run instead of cmd
	// (nil: keep cmd) and/or keys to type once the session is up. An error says it can't; the
	// session still starts, and its pane says why.
	RemoteControl(spec v1.ProgramSpec, name string, cmd []string) (newCmd []string, keys string, err error)
}

// LoginDelivery is one login: the key it has in the target's secret, and where the program reads it,
// a file under its home or an environment variable.
type LoginDelivery struct {
	Key  string
	File string
	Env  string
}

var programs = map[string]Program{}

func Register(p Program) { programs[strings.ToLower(p.Kind())] = p }

func Get(kind string) (Program, bool) {
	p, ok := programs[strings.ToLower(kind)]
	return p, ok
}

func Kinds() []string {
	out := make([]string, 0, len(programs))
	for k := range programs {
		out = append(out, k)
	}
	return out
}

// Truster is a Program that asks whether each new folder may be trusted. Trust is a command, run where the
// program runs, that says yes for dir; running it again changes nothing.
type Truster interface {
	Trust(dir string) []string
}

// Preparer is a Program that sets up its home before its first session in an agent.
type Preparer interface {
	Prepare(home, workdir string) error
}
