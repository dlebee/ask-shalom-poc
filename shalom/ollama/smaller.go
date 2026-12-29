package ollama

import (
	"bytes"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
)

// A model on this machine reads a large picture for a long time and sees hardly more in it.
const side = 1000

// smaller has no side longer than that. What it can't read stays as it is.
func smaller(data []byte) []byte {
	in, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data
	}
	b := in.Bounds()
	w, h := b.Dx(), b.Dy()
	if max(w, h) <= side {
		return data
	}
	nw, nh := max(1, w*side/max(w, h)), max(1, h*side/max(w, h))
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := range nh {
		y0, y1 := y*h/nh, max((y+1)*h/nh, y*h/nh+1)
		for x := range nw {
			x0, x1 := x*w/nw, max((x+1)*w/nw, x*w/nw+1)
			var r, g, bl, n uint32
			for yy := y0; yy < y1; yy++ { // the average of what comes together, or thin lines would go
				for xx := x0; xx < x1; xx++ {
					cr, cg, cb, ca := in.At(b.Min.X+xx, b.Min.Y+yy).RGBA()
					w := 0xffff - ca // on white
					r, g, bl, n = r+(cr+w)>>8, g+(cg+w)>>8, bl+(cb+w)>>8, n+1
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(bl / n), 255})
		}
	}
	var o bytes.Buffer
	if jpeg.Encode(&o, out, &jpeg.Options{Quality: 90}) != nil {
		return data
	}
	return o.Bytes()
}
