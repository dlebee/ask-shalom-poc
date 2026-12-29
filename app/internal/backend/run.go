package backend

import (
	"context"
	"errors"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/runs"
	"github.com/dlebee/ask-shalom-poc/target"
)

// Run runs a command a session shows, in the folder of the session, on this computer. It is for the user's own
// press: nothing Shalom can call leads here, and the session isn't told unless the user sends it the output.
func (b *Backend) Run(p PaneRef, command string) (string, error) {
	sc, err := b.sessions(p)
	if err != nil {
		return "", err
	}
	defer sc.Close()
	f, ok := sc.(target.Folders)
	if !ok {
		return "", errors.New("this session isn't on this computer")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dir, err := f.Folder(ctx, p.Session)
	if err != nil {
		return "", err
	}
	return b.runs.Start(dir, command)
}

func (b *Backend) RunState(id string) (runs.State, error) { return b.runs.State(id) }

// RunType answers what a command asks. It isn't kept or logged.
func (b *Backend) RunType(id, text string) error { return b.runs.Type(id, text) }

func (b *Backend) RunStop(id string) error { return b.runs.Stop(id) }
