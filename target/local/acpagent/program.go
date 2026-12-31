// Package acpagent is Cursor's, Grok Build's and OpenCode's agent programs on this computer, all through the Agent Client Protocol.
// The conversations are the owner's own in that program; the ones gone on with here run in one process of it, under the
// permissions the owner gave the program. What those don't cover is asked, or checked by the program itself (asks.go).
package acpagent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/dlebee/ask-shalom-poc/acp"
	"github.com/dlebee/ask-shalom-poc/pictures"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom/cli"
	"github.com/dlebee/ask-shalom-poc/target"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
	"github.com/dlebee/ask-shalom-poc/target/local/openmodels"
	"github.com/dlebee/ask-shalom-poc/target/local/tally"
)

const (
	KindCursor = "cursor"
	KindGrok   = "grok"
)

type Program struct {
	kind, name string
	command    func() ([]string, error)
	auto       bool                                    // it can check its steps by itself instead of asking (asks.go)
	trust      string                                  // what to do about a folder it doesn't trust yet
	env        func(context.Context) ([]string, error) // nil: this program's
	version    func() string                           // of what env gives; nil: that doesn't change
	servers    *openmodels.Servers                     // OpenCode's

	home string
	temp []string // conversations in these folders aren't the owner's work
	dir  string   // for the app's files about them
	now  func() time.Time

	counts tally.Book

	state
}

func newProgram(kind, name string) *Program {
	home, _ := os.UserHomeDir()
	p := &Program{kind: kind, name: name, home: here.Real(home), dir: filepath.Join(home, ".shalom", kind), now: time.Now,
		temp: []string{"/tmp", "/private/tmp", "/var/folders", "/private/var/folders", filepath.Clean(os.TempDir())}}
	p.counts.Path = filepath.Join(home, ".shalom", "statistics", kind+".json")
	p.convs = map[string]*conv{}
	p.ids = map[string]string{}
	return p
}

// Cursor has the conversations started through this protocol only: Cursor's program doesn't tell others about those of
// its terminal or its app.
func Cursor() *Program {
	p := newProgram(KindCursor, "Cursor")
	p.command = func() ([]string, error) {
		bin, err := cli.Find("cursor-agent")
		if err != nil {
			return nil, errors.New("Cursor's command isn't on this Mac (no cursor-agent found)")
		}
		return acp.Cursor(bin, false), nil // the owner says which folders it may work in, to Cursor itself
	}
	p.trust = "run cursor-agent in a terminal there once, and say yes"
	return p
}

func Grok() *Program {
	p := newProgram(KindGrok, "Grok Build")
	p.auto = true
	p.command = func() ([]string, error) {
		bin := cli.Grok()
		if bin == "" {
			return nil, errors.New("Grok Build isn't on this Mac")
		}
		return acp.Grok(bin), nil
	}
	p.trust = "run grok in a terminal there once, and say yes"
	return p
}

func (p *Program) Kind() string { return p.kind }

func (p *Program) Role() string {
	return "The user's own computer. Its sessions are the ones the user has in " + p.name + " on it, one per topic. Sessions can be started, written to and stopped."
}

func (p *Program) Sessions() target.SessionClient { return &client{p} }

// Missing says why it can't be added on this computer, if so.
func (p *Program) Missing() error {
	_, err := p.command()
	return err
}

// Near has it offer the folders another program works in, to start in.
func (p *Program) Near(f func(context.Context) []session.Workspace) { p.near = f }

// Without leaves out the conversations another program shows already. That is how the same one isn't there twice when
// Grok Build lists Cursor's.
func (p *Program) Without(q *Program) { p.not = q.has }

func (p *Program) pictures() string { return filepath.Join(p.dir, "pictures") }

func (p *Program) WritePicture(name string, data []byte) (string, error) {
	return pictures.Save(p.pictures(), name, data, p.now())
}
