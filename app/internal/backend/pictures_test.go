package backend

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/files"
	"github.com/dlebee/ask-shalom-poc/session"
)

const dot = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="

// The picture is found again by the message that names it, or the conversation couldn't show it.
func TestPictureInMessage(t *testing.T) {
	for _, at := range []string{"/Users/x/.shalom/pictures/20261229-180000-ab12cd34.png", "/home/agent/.shalom-pictures/20261229-180000-ab12cd34.jpg"} {
		fs := files.Find([]session.Message{{Role: session.RoleYou, Text: "What is this? [picture, open it to see it: " + at + "]"}})
		if len(fs) != 1 || fs[0].Path != at || fs[0].Kind != "image" {
			t.Errorf("%s: %+v", at, fs)
		}
	}
	if b, err := base64.StdEncoding.DecodeString(dot); err != nil || !strings.HasPrefix(string(b), "\x89PNG") {
		t.Fatal(err)
	}
}
