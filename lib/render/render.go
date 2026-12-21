// Package render turns screen content into a panel-sized 1-bit frame and a
// report of how it fit.
package render

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"

	mdpng "github.com/justmiles/epd/lib/md-png"
	"github.com/justmiles/epd/lib/panel"
)

// Result is a rendered screen.
type Result struct {
	// Frame is the panel-sized 1-bit frame. Content beyond the panel height
	// is cropped; check OverflowPx before displaying it.
	Frame *panel.Frame
	// OverflowPx is how many pixels the content's natural height exceeds
	// the panel height (0 when it fits).
	OverflowPx int
	// Preview is a PNG of the content at its natural height, 1-bit, so an
	// overflowing render can be inspected in full.
	Preview []byte
}

// Markdown renders GitHub Flavored Markdown at the panel width, measuring its
// natural height to detect overflow.
func Markdown(src string, width, height int) (*Result, error) {
	var buf bytes.Buffer
	if err := mdpng.Convert([]byte(src), &buf, mdpng.WithWidth(width)); err != nil {
		return nil, fmt.Errorf("render markdown: %w", err)
	}
	img, err := png.Decode(&buf)
	if err != nil {
		return nil, fmt.Errorf("render markdown: %w", err)
	}

	natural := img.Bounds().Dy()
	full := whiteCanvas(width, max(natural, height))
	draw.Draw(full, img.Bounds().Sub(img.Bounds().Min), img, img.Bounds().Min, draw.Src)

	res := &Result{Frame: panel.FromImage(full, width, height)}
	if natural > height {
		res.OverflowPx = natural - height
	}
	preview := panel.FromImage(full, width, max(natural, height))
	if res.Preview, err = EncodePNG(preview); err != nil {
		return nil, err
	}
	return res, nil
}

// EncodePNG encodes a frame as a 1-bit PNG.
func EncodePNG(f *panel.Frame) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, f.Image()); err != nil {
		return nil, fmt.Errorf("encode png: %w", err)
	}
	return buf.Bytes(), nil
}

func whiteCanvas(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	return img
}
