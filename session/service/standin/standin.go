// Package standin is a stand-in program for trying the session service where no coding agent is
// signed in: a shell loop that works for a few seconds on each line, asks before "delete", and fails
// on "fail". Kind "standin"; never used by a real Agent.
package standin

import (
	"errors"
	"strings"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/session"
)

type Program struct{}

func init() { program.Register(Program{}) }

const script = `echo "stand-in agent $SHALOM_SESSION ready"
handle() {
  case "$1" in
    *delete*) printf 'Delete files? (y/n) '; read -r a
      if [ "$a" = y ]; then echo "deleted"; else echo "kept the files"; fi ;;
    fail*) echo "ERROR: the model failed"; exit 3 ;;
    *) echo "[working] $1"; sleep 4; echo "answer: did $1" ;;
  esac
}
[ -n "$1" ] && handle "$1"
while printf '> '; IFS= read -r line; do handle "$line"; done`

func (Program) Kind() string                  { return "standin" }
func (Program) Validate(v1.ProgramSpec) error { return nil }
func (Program) Image(v1.ProgramSpec) string   { return "" }
func (Program) Install() []string             { return nil }
func (Program) LoginCheck() []string          { return []string{"true"} }
func (Program) SessionCommand(_ v1.ProgramSpec, name, _, prompt string) []string {
	return []string{"bash", "-c", script, name, prompt}
}

func (Program) ResumeCommand(v1.ProgramSpec, string, string, string) []string { return nil }
func (Program) Transcript(string) []string                                    { return nil }
func (Program) ContextUse([]string, string) (int, int)                        { return 0, 0 }
func (Program) Resumable(string) []string                                     { return nil }
func (Program) Models() []string                                              { return nil }
func (Program) ParseModels(string) []session.Model                            { return nil }
func (Program) Use(s v1.ProgramSpec, _ session.ModelPick) v1.ProgramSpec      { return s }
func (Program) Switch(session.ModelPick) []string                             { return nil }
func (Program) Switched([]string) (string, bool)                              { return "", false }
func (Program) Settings() string                                              { return "" }
func (Program) ModelOn([]string, string) string                               { return "" }
func (Program) ParseTranscript(string) []session.Message                      { return nil }

func (Program) RemoteControl(v1.ProgramSpec, string, []string) ([]string, string, error) {
	return nil, "", errors.New("not supported by the stand-in")
}

func (Program) Login() program.LoginDelivery { return program.LoginDelivery{} }

func (Program) Answer(_ []string, approve bool) (string, error) {
	if approve {
		return "y Enter", nil
	}
	return "n Enter", nil
}

func (Program) State(screen []string) (v1.SessionState, string) {
	if len(screen) == 0 {
		return v1.SessionIdle, ""
	}
	l := strings.TrimSpace(screen[len(screen)-1])
	switch {
	case strings.HasPrefix(l, "Delete files?"):
		return v1.SessionNeedsYou, "Delete files?"
	case strings.HasPrefix(l, "[working]"):
		return v1.SessionRunning, ""
	case strings.HasPrefix(l, "ERROR:"):
		return v1.SessionFailed, l
	}
	return v1.SessionIdle, ""
}
