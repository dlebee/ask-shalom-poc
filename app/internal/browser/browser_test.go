package browser

import (
	"errors"
	"testing"
	"unsafe"
)

func TestAddress(t *testing.T) {
	for typed, want := range map[string]string{
		"3000": "http://localhost:3000", ":5173/a": "http://localhost:5173/a", "localhost:3000": "http://localhost:3000", "localhost": "http://localhost",
		"127.0.0.1:80/x?y=1": "http://127.0.0.1:80/x?y=1", "[::1]:8080": "http://[::1]:8080", "192.168.1.4": "http://192.168.1.4", "studio.local:81": "http://studio.local:81",
		"example.com": "https://example.com", " example.com/a#b ": "https://example.com/a#b", "example.com:8443": "https://example.com:8443", "http://example.com": "http://example.com", "//example.com": "https://example.com", "HTTPS://Example.com": "https://Example.com",
		"": "", "hello": "", "two words": "", "file:///etc/passwd": "", "wails://localhost/": "", "javascript:alert(1)": "", "data:text/html,x": "", "about:blank": "", "mailto:a@example.com": "", "ftp://example.com": "", "http://": "",
	} {
		got, err := Address(typed)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("%q: %q %v, not %q", typed, got, err, want)
		}
	}
}

func TestMay(t *testing.T) {
	for to, want := range map[string][2]bool{
		"https://example.com/": {true, true}, "HTTP://localhost:3000/x": {true, true}, "about:blank": {true, true}, "about:srcdoc": {false, true},
		"blob:https://example.com/1": {true, true}, "blob:null/1": {false, true}, "data:text/html,x": {false, true},
		"file:///etc/passwd": {}, "wails://localhost/": {}, "wails://wails/runtime.js": {}, "blob:wails://localhost/1": {}, "blob:file:///1": {}, "javascript:alert(1)": {}, "mailto:a@b.c": {}, "x-apple.systempreferences:": {}, "vscode://file/x": {}, "about:config": {}, "https:": {}, "": {}, "%": {},
	} {
		if got := [2]bool{may(to, false), may(to, true)}; got != want {
			t.Errorf("%q: %v, not %v", to, got, want)
		}
	}
}

type seen struct{ log *string }

func (s seen) load(u string) { *s.log += " load " + u }
func (s seen) do(w string)   { *s.log += " " + w }
func (s seen) place(Place)   { *s.log += " place" }
func (s seen) hide()         { *s.log += " hide" }
func (s seen) close()        { *s.log += " close" }

func TestPages(t *testing.T) {
	if _, err := New(nil, nil, nil).Open("a"); !errors.Is(err, ErrNone) {
		t.Fatal(err)
	}
	New(nil, nil, nil).Hide()
	var told []State
	b := New(func() unsafe.Pointer { return nil }, func(f func()) { f() }, func(s State) { told = append(told, s) })
	var one, two string
	b.pages["page-1"] = &page{n: 1, v: seen{&one}, state: State{ID: "page-1"}}
	b.pages["page-2"] = &page{n: 2, v: seen{&two}, state: State{ID: "page-2"}}
	at := Place{Width: 100, Height: 100, Across: 800, Down: 600}
	for _, err := range []error{b.Go("page-1", "3000"), b.Show("page-1", at), b.Show("page-2", Place{}), b.Do("page-2", "reload")} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range []error{b.Go("page-1", "file:///etc/passwd"), b.Do("page-1", "eval"), b.Go("page-9", "3000"), b.Show("page-9", at)} {
		if err == nil {
			t.Fatal("that went through")
		}
	}
	b.heard(1, func(s *State) { s.Title = "x" })
	b.heard(1, func(s *State) { s.Title = "x" })
	b.Close("page-1")
	b.heard(1, func(s *State) { s.Title = "y" })
	if one != " load http://localhost:3000 place hide close" || two != " hide hide reload" || len(told) != 1 {
		t.Fatalf("%q %q %v", one, two, told)
	}
	b.stores["a"] = 1
	b.Renamed("a", "b")
	if b.stores["b"] != 1 || b.stores["a"] == 1 {
		t.Fatal(b.stores)
	}
}
