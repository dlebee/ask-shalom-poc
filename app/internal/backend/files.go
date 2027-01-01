package backend

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/dlebee/ask-shalom-poc/app/internal/folder"
	"github.com/dlebee/ask-shalom-poc/files"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
)

const (
	maxFile = 25 << 20
	maxText = 2 << 20 // more than this is not for reading in a pane
)

// FileView is one of an agent's files, ready to show.
type FileView struct {
	files.File
	Size int `json:"size"`
	// Version changes with what is in the file.
	Version string `json:"version"`
	// Same: it is still the version you have, so neither Text nor Data comes along.
	Same bool `json:"same,omitempty"`
	// Text for pages, documents, data and code; Data (a data: address) for pictures and PDFs.
	Text string `json:"text,omitempty"`
	Data string `json:"data,omitempty"`
	// Web: the page loads things from the internet or from files next to it, which the app keeps out.
	Web bool `json:"web,omitempty"`
	// Browser: it can also be opened outside the app.
	Browser bool `json:"browser,omitempty"`
	// Here: it is on this computer, so the Finder can show it.
	Here bool `json:"here,omitempty"`
}

// FileAt says that Shalom wants a file shown.
type FileAt struct {
	PaneRef
	Path string `json:"path"`
}

// fetch reads a file the session shows on its pane or names in its conversation, or on this computer, one in the folder it
// works in. No other: the agent's disk also has its login on it.
func (b *Backend) fetch(p PaneRef, path string) (files.File, []byte, error) {
	f, _, data, err := b.fetchAt(p, path)
	return f, data, err
}

// fetchAt also says where the file is when it is on this computer.
func (b *Backend) fetchAt(p PaneRef, path string) (files.File, string, []byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sc, err := b.sessions(p)
	if err != nil {
		return files.File{}, "", nil, err
	}
	defer sc.Close()
	if in, ok := sc.(target.Folders); ok && filepath.IsLocal(path) { // from the list of its folder (tools.go)
		if dir, err := in.Folder(ctx, p.Session); err == nil {
			if at, data, err := folder.Read(dir, path, maxFile); err == nil {
				return files.File{Path: path, Name: filepath.Base(path), Kind: cmp.Or(files.Kind(path), "code")}, at, data, nil
			}
		}
	}
	f, err := named(ctx, sc, p.Session, path)
	if err != nil {
		return files.File{}, "", nil, err
	}
	if here, ok := sc.(target.Here); ok {
		at, data, err := here.ReadHere(ctx, p.Session, path, maxFile)
		return f, at, data, err
	}
	ref, _ := b.ref(p.Target)
	t, err := b.fl.get(ctx, ref)
	if err != nil {
		return files.File{}, "", nil, err
	}
	data, err := t.ReadFile(ctx, target.AgentRef{Namespace: p.Namespace, Name: p.Agent}, path, maxFile)
	return f, "", data, err
}

// named is the file with that path that the session has on its pane or names in its conversation.
func named(ctx context.Context, sc target.SessionClient, name, path string) (files.File, error) {
	if files.Kind(path) == "page" && !files.Secret(path) {
		ss, err := sc.List(ctx)
		if err != nil {
			return files.File{}, err
		}
		if slices.ContainsFunc(ss, func(s session.Session) bool { return s.Name == name && s.Page != nil && s.Page.Path == path }) {
			return files.File{Path: path, Name: filepath.Base(path), Kind: "page", Listed: true}, nil
		}
	}
	c, err := sc.Chat(ctx, name)
	if err != nil {
		return files.File{}, err
	}
	all := files.Find(c.Messages)
	i := slices.IndexFunc(all, func(f files.File) bool { return f.Path == path })
	if i < 0 {
		return files.File{}, errors.New("this session doesn't mention that file")
	}
	return all[i], nil
}

// outside finds what a page would load from elsewhere.
var outside = regexp.MustCompile(`(?i)<(?:script|img|iframe|video|audio|source|embed)\b[^>]*\bsrc\s*=\s*["']?(?:[^"'\s>d#]|d[^a])|<link\b[^>]*\bhref\s*=\s*["']?(?:[^"'\s>d#]|d[^a])|@import|\bfetch\(`)

// OpenFile reads a file to show it. have is the version you show already, or "".
func (b *Backend) OpenFile(p PaneRef, path, have string) (FileView, error) {
	f, at, data, err := b.fetchAt(p, path)
	if err != nil {
		return FileView{}, err
	}
	sum := sha256.Sum256(data)
	v := FileView{File: f, Size: len(data), Browser: inBrowser(f), Here: at != "", Version: hex.EncodeToString(sum[:8])}
	if v.Same = v.Version == have; v.Same {
		return v, nil
	}
	switch f.Kind {
	case "image":
		mime := "image/svg+xml"
		if !strings.EqualFold(filepath.Ext(f.Name), ".svg") {
			mime = http.DetectContentType(data)
			if !strings.HasPrefix(mime, "image/") {
				return v, errors.New("that isn't a picture")
			}
		}
		v.Data = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
	case "pdf":
		if !bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-")) { // some have a few bytes before it
			return v, errors.New("that isn't a PDF, or it isn't finished yet")
		}
		v.Data = "data:application/pdf;base64," + base64.StdEncoding.EncodeToString(data)
	default:
		if !utf8.Valid(data) {
			return v, errors.New("it isn't text, so there is nothing to show; you can save it")
		}
		if len(data) > maxText && f.Kind != "page" {
			data = data[:maxText]
			for !utf8.Valid(data) {
				data = data[:len(data)-1]
			}
		}
		v.Text = string(data)
		v.Web = f.Kind == "page" && outside.Match(data)
	}
	return v, nil
}

// inBrowser: only kinds that a browser shows and nothing would run as a program.
func inBrowser(f files.File) bool { return f.Kind == "page" || f.Kind == "pdf" || f.Kind == "image" }

// OpenFileOutside puts a copy in the app's cache and opens it in the browser.
func (b *Backend) OpenFileOutside(p PaneRef, path string) error {
	f, at, data, err := b.fetchAt(p, path)
	if err != nil {
		return err
	}
	if !inBrowser(f) {
		return errors.New("save it to open it with another app")
	}
	if at != "" { // the file itself, so that a page finds what is next to it
		return application.Get().Browser.OpenFile(at)
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(paneKey(p) + path))
	dir = filepath.Join(dir, "Ask Shalom", "files", hex.EncodeToString(sum[:6]))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	local := filepath.Join(dir, filepath.Base(f.Name))
	if err := os.WriteFile(local, data, 0o600); err != nil {
		return err
	}
	return application.Get().Browser.OpenFile(local)
}

// ShowInFinder opens the folder a file of this computer is in, with the file selected. The path is one the session names or shows,
// or one from the list of its folder, folders too, and "" for that folder itself. Nothing is read.
func (b *Backend) ShowInFinder(p PaneRef, path string) error {
	at, err := b.whereIs(p, path)
	if err != nil {
		return err
	}
	if b.w.Reveal == nil {
		return errors.New("not with demo data")
	}
	return b.w.Reveal(at)
}

func (b *Backend) whereIs(p PaneRef, path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	sc, err := b.sessions(p)
	if err != nil {
		return "", err
	}
	defer sc.Close()
	if in, ok := sc.(target.Folders); ok && (path == "" || filepath.IsLocal(path)) {
		if dir, err := in.Folder(ctx, p.Session); err == nil {
			if at, err := folder.At(dir, path); err == nil {
				return at, nil
			}
		}
	}
	here, ok := sc.(target.Here)
	if !ok {
		return "", errors.New("that file isn't on this computer")
	}
	if _, err := named(ctx, sc, p.Session, path); err != nil {
		return "", err
	}
	at, _, err := here.ReadHere(ctx, p.Session, path, 0) // where it is, not what is in it
	if err != nil && !errors.Is(err, target.ErrTooBig) {
		return "", err
	}
	return at, nil
}

// ChooseFolder has the user choose or make a folder in the system's own window, beginning at from; "" when cancelled.
func (b *Backend) ChooseFolder(from string) (string, error) {
	app := application.Get()
	if app == nil {
		return "", errors.New("there is no window to choose in")
	}
	if st, err := os.Stat(from); from == "" || err != nil || !st.IsDir() {
		from, _ = os.UserHomeDir()
	}
	d := app.Dialog.OpenFile().SetTitle("Choose a folder").SetMessage("The folder the session works in").SetButtonText("Choose").
		CanChooseDirectories(true).CanChooseFiles(false).CanCreateDirectories(true).SetDirectory(from)
	if w := app.Window.Current(); w != nil {
		d.AttachToWindow(w)
	}
	return d.PromptForSingleSelection()
}

// SaveFile asks where to save a copy; "" when cancelled.
func (b *Backend) SaveFile(p PaneRef, path string) (string, error) {
	f, data, err := b.fetch(p, path)
	if err != nil {
		return "", err
	}
	d := application.Get().Dialog.SaveFile().SetFilename(filepath.Base(f.Name)).CanCreateDirectories(true)
	if home, err := os.UserHomeDir(); err == nil {
		d.SetDirectory(filepath.Join(home, "Downloads"))
	}
	to, err := d.PromptForSingleSelection()
	if err != nil || to == "" {
		return "", err
	}
	return to, os.WriteFile(to, data, 0o644)
}
