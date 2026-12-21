package render

import (
	"image"
	"image/draw"

	"github.com/justmiles/epd/lib/panel"
)

// MarkerSize is the side of the error marker square, in pixels; it sits
// MarkerMargin pixels in from the top-right corner.
const (
	MarkerSize   = 22
	MarkerMargin = 4
)

// ErrorMarker returns a copy of f with a small "!" badge (white on a black
// square) in the top-right corner, flagging a screen that is stale because
// its last re-render failed.
func ErrorMarker(f *panel.Frame) *panel.Frame {
	img := f.Image()
	x0, y0 := f.Width-MarkerSize-MarkerMargin, MarkerMargin
	if x0 < 0 || y0+MarkerSize > f.Height {
		return f
	}
	black, white := image.NewUniform(img.Palette[1]), image.NewUniform(img.Palette[0])
	fill := func(c *image.Uniform, x1, y1, x2, y2 int) {
		draw.Draw(img, image.Rect(x0+x1, y0+y1, x0+x2, y0+y2), c, image.Point{}, draw.Src)
	}
	fill(black, 0, 0, MarkerSize, MarkerSize)
	fill(white, 9, 4, 13, 13)  // bar
	fill(white, 9, 15, 13, 18) // dot
	return panel.FromImage(img, f.Width, f.Height)
}
