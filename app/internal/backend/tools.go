package backend

import (
	"context"
	"errors"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/browser"
	"github.com/dlebee/ask-shalom-poc/app/internal/folder"
	"github.com/dlebee/ask-shalom-poc/app/internal/simulator"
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

// Devices are the simulated iPhones and Androids of this Mac. They belong to no session.
func (b *Backend) Devices(ctx context.Context) simulator.List { return b.devices.List(ctx) }

// DeviceOn starts one; DeviceOff turns off one that was started here.
func (b *Backend) DeviceOn(ctx context.Context, id string) error { return b.devices.Boot(ctx, id) }

func (b *Backend) DeviceOff(ctx context.Context, id string) error { return b.devices.Off(ctx, id) }

// DeviceLook is what is on its screen. have is the version you show already, or "".
func (b *Backend) DeviceLook(ctx context.Context, id, have string) (simulator.Picture, error) {
	return b.devices.Look(ctx, id, have)
}

// DeviceTouch taps, presses long or swipes on an Android, in parts of its screen from 0 to 1.
func (b *Backend) DeviceTouch(ctx context.Context, id string, x, y, toX, toY float64, ms int) error {
	return b.devices.Touch(ctx, id, x, y, toX, toY, ms)
}

// DeviceFinger puts a finger on an iPhone (down), moves it, or takes it off (up).
func (b *Backend) DeviceFinger(ctx context.Context, id, how string, x, y float64) error {
	return b.devices.Finger(ctx, id, how, x, y)
}

func (b *Backend) DeviceType(ctx context.Context, id, text string) error {
	return b.devices.Type(ctx, id, text)
}

func (b *Backend) DevicePress(ctx context.Context, id, key string) error {
	return b.devices.Press(ctx, id, key)
}

func (b *Backend) DeviceLink(ctx context.Context, id, to string) error {
	return b.devices.Link(ctx, id, to)
}

func (b *Backend) DeviceDark(ctx context.Context, id string, dark bool) error {
	return b.devices.Dark(ctx, id, dark)
}

// DeviceWindow opens Apple's own window for an iPhone.
func (b *Backend) DeviceWindow(ctx context.Context, id string) error {
	return b.devices.Window(ctx, id)
}
