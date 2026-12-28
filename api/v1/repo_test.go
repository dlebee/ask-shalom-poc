package v1

import (
	"strings"
	"testing"
)

func TestRepoValidate(t *testing.T) {
	ok := []Repo{{URL: "https://github.com/a/b.git"}, {URL: "https://github.com/a/b", Branch: "main", Path: "src/b"}}
	for _, r := range ok {
		if err := r.Validate(); err != nil {
			t.Errorf("%v: %v", r, err)
		}
	}
	bad := []Repo{{URL: "http://github.com/a/b"}, {URL: "git@github.com:a/b.git"}, {URL: "https://u:p@github.com/a/b"},
		{URL: "https://github.com/a/b'; rm -rf /"}, {URL: "https://github.com/a/b", Path: "../x"}, {URL: "https://github.com/a/b", Branch: "--upload-pack=x"}}
	for _, r := range bad {
		if r.Validate() == nil {
			t.Errorf("%v: want an error", r)
		}
	}
	s, err := CloneScript("/w", ok)
	if err != nil || !strings.Contains(s, "git clone --depth 50 'https://github.com/a/b.git' '/w/b'") {
		t.Fatalf("%v %q", err, s)
	}
}
