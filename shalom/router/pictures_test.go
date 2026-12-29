package router

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/pictures"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/models"
	"github.com/dlebee/ask-shalom-poc/shalom/tools"
)

// TestPictures shows a real model (ROUTE_MODEL) a yellow disc on green, as large as the app sends them.
func TestPictures(t *testing.T) {
	name := os.Getenv("ROUTE_MODEL")
	if name == "" {
		t.Skip("ROUTE_MODEL is not set")
	}
	dir := t.TempDir()
	was := pictures.Dir
	pictures.Dir = func() string { return dir }
	defer func() { pictures.Dir = was }()
	img := image.NewRGBA(image.Rect(0, 0, 2000, 1300))
	for y := range 1300 {
		for x := range 2000 {
			c := color.RGBA{0, 130, 40, 255}
			if (x-1000)*(x-1000)+(y-650)*(y-650) < 400*400 {
				c = color.RGBA{250, 220, 0, 255}
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	at, err := pictures.Save(dir, "20261229-180000-aa.png", b.Bytes(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	m, done, err := models.New(name)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	r := New(m, tools.New(nil), nil)
	for _, c := range [][]string{ // the words; the tool or reply; words of it
		{"What do you see in this picture?", "reply", "yellow", "green"},
		{"Which shape and which colors are in this picture? Tell me yourself.", "reply", "circle", "yellow"},
		{"Make the logo look like this.", "send_to_session"},
		{"Ask docs to put this picture on the first page.", "send_to_session"},
	} {
		start := time.Now()
		a, err := m.Chat(t.Context(), []shalom.Message{{Role: "system", Content: systemPrompt}, {Role: "system", Content: note},
			{Role: "user", Content: fmt.Sprintf(looking, "home/agents/coder", "panes", pictures.Only(c[0], []string{at}))}}, r.schema())
		got := "reply"
		if len(a.ToolCalls) > 0 {
			got = a.ToolCalls[0].Name
		}
		t.Logf("%q in %v: %s %q %v %v", c[0], time.Since(start).Round(100*time.Millisecond), got, a.Content, a.ToolCalls, err)
		if err != nil || got != c[1] {
			t.Error("wrong")
		}
		for _, w := range c[2:] {
			if !strings.Contains(strings.ToLower(a.Content), w) {
				t.Errorf("no %q", w)
			}
		}
	}
}

func TestAlong(t *testing.T) {
	past := []shalom.Message{{Role: "user", Content: pictures.Only("Look", []string{"/a.png"})}, {Role: "assistant", Content: "A cat."}, {Role: "user", Content: "Nice."}}
	for _, c := range [][3]string{ // what the user says now, what the model passes on, what goes along
		{pictures.Only("Use this", []string{"/b.png"}), "Use this", "/b.png"},
		{"Give that picture to docs", "Use this picture", "/a.png"},
		{"Send it to docs", pictures.Only("Look", []string{"/a.pgn"}), "/a.png"},
		{"Run the tests", "Run the tests", ""},
	} {
		if got := strings.Join(along(c[0], c[1], past), " "); got != c[2] {
			t.Errorf("%q: %q", c[0], got)
		}
	}
}
