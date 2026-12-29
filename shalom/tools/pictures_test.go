package tools

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/pictures"
	"github.com/dlebee/ask-shalom-poc/target"
	"github.com/dlebee/ask-shalom-poc/target/fake"
)

type far struct {
	target.Target
	got map[string]string
}

func (f far) WritePicture(_ context.Context, ref target.AgentRef, name string, data []byte) (string, error) {
	f.got[ref.Name+"/"+name] = string(data)
	return "/home/agent/" + name, nil
}

// A picture sent to Shalom goes along to where the agent runs.
func TestCarry(t *testing.T) {
	dir := t.TempDir()
	was := pictures.Dir
	pictures.Dir = func() string { return dir }
	defer func() { pictures.Dir = was }()
	at, err := pictures.Save(dir, "20261229-1-a.png", []byte("\x89PNG\r\n\x1a\n"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	fake.Forget("picture-test")
	s := New([]target.Ref{{Name: "picture-test", Platform: fake.Platform}})
	defer s.Close()
	in, err := s.target(t.Context(), "picture-test")
	if err != nil {
		t.Fatal(err)
	}
	f := far{in, map[string]string{}}
	s.targets["picture-test"] = f
	e, err := s.resolve(t.Context(), "builder", "")
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.sessions(t.Context(), e)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.carry(t.Context(), e, c, pictures.Only("Like this", []string{at}))
	if want := pictures.Only("Like this", []string{"/home/agent/" + filepath.Base(at)}); err != nil || got != want {
		t.Errorf("%q %v", got, err)
	}
	if !strings.HasPrefix(f.got["builder/"+filepath.Base(at)], "\x89PNG") {
		t.Error(f.got)
	}
	if got, err := s.carry(t.Context(), e, c, "No picture"); got != "No picture" || err != nil {
		t.Error(got, err)
	}
	other := pictures.Only("x", []string{"/etc/passwd.png"})
	if got, _ := s.carry(t.Context(), e, c, other); got != other || len(f.got) != 1 {
		t.Error("copied what wasn't sent to Shalom")
	}
}
