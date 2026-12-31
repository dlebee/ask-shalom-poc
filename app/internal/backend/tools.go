package backend

import (
	"context"
	"errors"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/browser"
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

// OpenPage makes an empty page of the browser. The pages of one session share their cookies, and no others have them.
func (b *Backend) OpenPage(p PaneRef) (string, error) { return b.browser.Open(paneKey(p)) }

// PageState is how a page stands; EventBrowser tells what changes.
func (b *Backend) PageState(id string) (browser.State, error) { return b.browser.State(id) }

// PageGo goes to an address as the user typed it.
func (b *Backend) PageGo(id, typed string) error { return b.browser.Go(id, typed) }

// PageDo is back, forward, reload or stop.
func (b *Backend) PageDo(id, what string) error { return b.browser.Do(id, what) }

// ShowPage puts a page over that part of the window, and the others away.
func (b *Backend) ShowPage(id string, at browser.Place) error { return b.browser.Show(id, at) }

// HidePages puts all of them out of sight.
func (b *Backend) HidePages() { b.browser.Hide() }

func (b *Backend) ClosePage(id string) { b.browser.Close(id) }
