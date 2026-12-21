// Package panel defines the hardware seam for an e-paper panel: a 1-bit Frame,
// the Panel interface that drivers implement, and a recording Fake for tests.
package panel

import (
	"image"
	"image/color"
)

// Frame is a 1-bit bitmap in the panel's native layout: rows of packed bytes,
// most significant bit first, where a set bit is a black pixel.
type Frame struct {
	Width  int
	Height int
	Bits   []byte
}

// NewFrame returns an all-white frame of the given size.
func NewFrame(width, height int) *Frame {
	return &Frame{Width: width, Height: height, Bits: make([]byte, stride(width)*height)}
}

func stride(width int) int { return (width + 7) / 8 }

// Black reports whether the pixel at (x, y) is black.
func (f *Frame) Black(x, y int) bool {
	return f.Bits[y*stride(f.Width)+x/8]&(0x80>>(uint(x)%8)) != 0
}

func (f *Frame) setBlack(x, y int) {
	f.Bits[y*stride(f.Width)+x/8] |= 0x80 >> (uint(x) % 8)
}

var bw = color.Palette{color.White, color.Black}

// FromImage converts img to a width x height Frame by thresholding each pixel
// to the nearer of black or white. Pixels outside img's bounds are black.
func FromImage(img image.Image, width, height int) *Frame {
	f := NewFrame(width, height)
	b := img.Bounds()
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			black := true
			if x < b.Dx() && y < b.Dy() {
				black = bw.Index(img.At(b.Min.X+x, b.Min.Y+y)) == 1
			}
			if black {
				f.setBlack(x, y)
			}
		}
	}
	return f
}
