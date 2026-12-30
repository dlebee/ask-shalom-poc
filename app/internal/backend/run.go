package backend

import (
	"context"
	"errors"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/runs"
	"github.com/dlebee/ask-shalom-poc/target"
)

// Run runs a command a session shows, in the folder of the session, on this computer, in a terminal of
// that size inside the app. It is for the user's own
// press: nothing Shalom can call leads here, and the session isn't told unless the user sends it the output.
func (b *Backend) Run(p PaneRef, command string, cols, rows int) (string, error) {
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
	return b.runs.Start(dir, command, cols, rows)
}

// RunRead waits for what a command writes after that place, and gives it as it is, for a terminal to show.
func (b *Backend) RunRead(ctx context.Context, id string, from int64) (runs.Chunk, error) {
	return b.runs.Read(ctx, id, from)
}

// RunType is what the user types in there. It isn't kept or logged.
func (b *Backend) RunType(id, keys string) error { return b.runs.Write(id, keys) }

func (b *Backend) RunSize(id string, cols, rows int) error { return b.runs.Resize(id, cols, rows) }

func (b *Backend) RunStop(id string) error { return b.runs.Stop(id) }
