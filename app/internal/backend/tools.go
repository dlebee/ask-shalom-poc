package backend

import (
	"context"
	"errors"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/folder"
	"github.com/dlebee/ask-shalom-poc/target"
)

// The tools beside a session of this computer: the files of its folder, terminals there, a browser and simulators. They
// are for the user's own hands: nothing Shalom or a session can call leads here.

// folderOf is the folder a session of this computer works in.
func (b *Backend) folderOf(p PaneRef) (string, error) {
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
	return f.Folder(ctx, p.Session)
}

// Folder lists the session's folder and what is open in it: paths from there, "" being the folder itself. OpenFile and the
// others take the files it names.
func (b *Backend) Folder(ctx context.Context, p PaneRef, open []string) (folder.View, error) {
	dir, err := b.folderOf(p)
	if err != nil {
		return folder.View{}, err
	}
	return folder.Look(ctx, dir, open)
}

// OpenShell opens a terminal of that size in the session's folder, with the user's own shell. It is for RunRead and the others,
// and stays until RunStop or the end of the app.
func (b *Backend) OpenShell(p PaneRef, cols, rows int) (string, error) {
	dir, err := b.folderOf(p)
	if err != nil {
		return "", err
	}
	return b.runs.Shell(dir, cols, rows)
}

// ShellBusy says whether something is still at work in it, that closing it would end.
func (b *Backend) ShellBusy(id string) bool { return b.runs.Busy(id) }
