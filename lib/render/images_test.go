package render_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/justmiles/epd/lib/icons"
	"github.com/justmiles/epd/lib/panel"
	"github.com/justmiles/epd/lib/render"
)

func TestGoldenIconRendersAtRequestedWidth(t *testing.T) {
	r := render.New()

	res, err := r.Markdown("![sun](icon:clear-day){width=64}", 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	ink := inkBounds(res.Frame)
	if ink.Dx() > 64 || ink.Dx() < 56 {
		t.Fatalf("icon ink is %dpx wide, want about 64", ink.Dx())
	}
	assertGolden(t, "icon-clear-day-64", res.Frame)
}

func TestGoldenEveryBundledIconRenders(t *testing.T) {
	r := render.New()
	var md strings.Builder
	for _, name := range icons.Names() {
		md.WriteString("![" + name + "](icon:" + name + "){width=48} ")
	}

	res, err := r.Markdown(md.String(), 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	if n := len(icons.Names()); n < 21 {
		t.Fatalf("icon set has %d names, want weather + status + arrows (21)", n)
	}
	assertGolden(t, "icon-set", res.Frame)
}

// gradientPNG is a horizontal white-to-black ramp.
func gradientPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetGray(x, y, color.Gray{Y: uint8(255 - x*255/(w-1))})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func dataURI(png []byte) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
}

// transitions counts black/white changes along row y between x0 and x1.
func transitions(f *panel.Frame, y, x0, x1 int) int {
	n := 0
	for x := x0 + 1; x < x1; x++ {
		if f.Black(x, y) != f.Black(x-1, y) {
			n++
		}
	}
	return n
}

func TestGoldenDataImageGradientIsDithered(t *testing.T) {
	r := render.New()

	res, err := r.Markdown("![ramp]("+dataURI(gradientPNG(t, 256, 64))+")", 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	ink := inkBounds(res.Frame)
	if ink.Dx() < 200 || ink.Dx() > 256 || ink.Dy() < 50 || ink.Dy() > 64 {
		t.Fatalf("image ink bounds = %v, want about 256x64", ink)
	}
	// A hard threshold flips once along a row; a dither pattern flips many
	// times through the midtones.
	y := ink.Min.Y + ink.Dy()/2
	if n := transitions(res.Frame, y, ink.Min.X, ink.Max.X); n < 40 {
		t.Fatalf("row %d has %d black/white transitions, want a dither pattern (>= 40)", y, n)
	}
	assertGolden(t, "data-gradient-dithered", res.Frame)
}

func TestDataImageHonoursWidth(t *testing.T) {
	r := render.New()

	res, err := r.Markdown("![ramp]("+dataURI(gradientPNG(t, 256, 64))+"){width=128}", 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	if ink := inkBounds(res.Frame); ink.Dx() > 128 || ink.Dy() > 32 {
		t.Fatalf("ink bounds = %v, want within 128x32", ink)
	}
}

func TestUndecodableDataImageIsAClearError(t *testing.T) {
	r := render.New()

	_, err := r.Markdown("![x](data:image/png;base64,bm90IGEgcG5n)", 800, 480)

	var imgErr *render.ImageError
	if !errors.As(err, &imgErr) || !strings.Contains(err.Error(), "data:image/png") {
		t.Fatalf("err = %v, want an ImageError naming the image", err)
	}
}

func TestUnknownImageSchemeIsAClearError(t *testing.T) {
	r := render.New()

	_, err := r.Markdown("![x](ftp://example.com/a.png)", 800, 480)

	if err == nil || !strings.Contains(err.Error(), `unsupported image scheme "ftp"`) {
		t.Fatalf("err = %v, want unsupported scheme error", err)
	}
}

func TestUnknownIconIsAClearError(t *testing.T) {
	r := render.New()

	_, err := r.Markdown("![x](icon:no-such-icon)", 800, 480)

	if err == nil || !strings.Contains(err.Error(), `unknown icon "no-such-icon"`) {
		t.Fatalf("err = %v, want unknown icon error", err)
	}
}
