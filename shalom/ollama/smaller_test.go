package ollama

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestSmaller(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2000, 700))
	for y := range 700 {
		for x := range 1000 {
			img.Set(x, y, color.NRGBA{200, 0, 0, 255}) // the right half stays clear
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	out, _, err := image.Decode(bytes.NewReader(smaller(b.Bytes())))
	if err != nil || out.Bounds().Dx() != 1000 || out.Bounds().Dy() != 350 {
		t.Fatal(err, out.Bounds())
	}
	r, g, _, _ := out.At(200, 100).RGBA()
	_, g2, _, _ := out.At(800, 100).RGBA()
	if r>>8 < 180 || g>>8 > 30 || g2>>8 < 240 {
		t.Error(r>>8, g>>8, g2>>8)
	}
	if got := smaller([]byte("x")); string(got) != "x" {
		t.Error("changed what it can't read")
	}
}
