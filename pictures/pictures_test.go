package pictures

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPictures(t *testing.T) {
	dir := t.TempDir()
	was := Dir
	Dir = func() string { return dir }
	defer func() { Dir = was }()
	now := time.Now()
	old, _ := Save(dir, "20260101-000000-a.png", []byte("x"), now)
	_ = os.Chtimes(old, now, now.Add(-31*24*time.Hour))
	at, err := Save(dir, "20260201-000000-b.png", []byte("\x89PNG\r\n\x1a\n"), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("an old one stays")
	}
	if _, mime, err := Open(at); err != nil || mime != "image/png" {
		t.Error(mime, err)
	}
	secret := filepath.Join(t.TempDir(), "x.png")
	_ = os.WriteFile(secret, []byte("\x89PNG\r\n\x1a\n"), 0o600)
	_ = os.Symlink(secret, filepath.Join(dir, "l.png"))
	_ = os.WriteFile(filepath.Join(dir, "t.png"), []byte("words"), 0o600)
	for _, p := range []string{secret, dir + "/../" + filepath.Base(filepath.Dir(secret)) + "/x.png", filepath.Join(dir, "l.png"), filepath.Join(dir, "t.png")} {
		if _, _, err := Open(p); err == nil {
			t.Error("opened", p)
		}
	}
	text := Only("Look at this", []string{"/a.png", "/b.png"})
	if in := In(text); len(in) != 2 || in[1] != "/b.png" {
		t.Error(in)
	}
	if got := Only(text, nil); got != "Look at this" {
		t.Errorf("%q", got)
	}
	with, look := Attach(dir, Only("Look", []string{at, "/gone.png"}))
	if len(look) != 1 || with == Only("Look", []string{at, "/gone.png"}) || Detach(with) != Only("Look", []string{at, "/gone.png"}) {
		t.Errorf("%q %d", with, len(look))
	}
}
