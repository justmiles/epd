package panel_test

import (
	"bytes"
	"image"
	"image/color"
	"testing"

	"github.com/justmiles/epd/lib/panel"
)

// A 16x2 image: row 0 is black in the first 8 columns and white in the rest;
// row 1 has mid-grey pixels on each side of the threshold.
func TestFromImageThresholdsToPackedBits(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 16, 2))
	for x := 0; x < 16; x++ {
		img.SetGray(x, 0, color.Gray{Y: 0xFF})
		img.SetGray(x, 1, color.Gray{Y: 0xFF})
	}
	for x := 0; x < 8; x++ {
		img.SetGray(x, 0, color.Gray{Y: 0x00})
	}
	img.SetGray(8, 1, color.Gray{Y: 0x40})  // dark grey -> black
	img.SetGray(15, 1, color.Gray{Y: 0xC0}) // light grey -> white

	f := panel.FromImage(img, 16, 2)

	if f.Width != 16 || f.Height != 2 {
		t.Fatalf("dimensions = %dx%d, want 16x2", f.Width, f.Height)
	}
	want := []byte{0xFF, 0x00, 0x00, 0x80}
	if !bytes.Equal(f.Bits, want) {
		t.Fatalf("bits = % X, want % X", f.Bits, want)
	}
	if !f.Black(0, 0) || f.Black(8, 0) || !f.Black(8, 1) || f.Black(15, 1) {
		t.Fatalf("Black() disagrees with packed bits")
	}
}

// Pixels outside a smaller source image are filled black, matching the
// existing conversion behaviour.
func TestFromImagePadsOutsideSourceAsBlack(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 8, 1))
	for x := 0; x < 8; x++ {
		img.SetGray(x, 0, color.Gray{Y: 0xFF})
	}

	f := panel.FromImage(img, 8, 2)

	want := []byte{0x00, 0xFF}
	if !bytes.Equal(f.Bits, want) {
		t.Fatalf("bits = % X, want % X", f.Bits, want)
	}
}

func TestFrameImageRoundTripsThroughFromImage(t *testing.T) {
	f := panel.NewFrame(16, 2)
	f.Bits = []byte{0xF0, 0x01, 0x80, 0x00}

	img := f.Image()

	if img.Bounds().Dx() != 16 || img.Bounds().Dy() != 2 {
		t.Fatalf("image is %v, want 16x2", img.Bounds())
	}
	if got := panel.FromImage(img, 16, 2); !bytes.Equal(got.Bits, f.Bits) {
		t.Fatalf("round trip bits = % X, want % X", got.Bits, f.Bits)
	}
}
