package render_test

import (
	"errors"
	"testing"

	"github.com/justmiles/epd/lib/render"
)

func TestGoldenImageIsCentredAndDitheredByDefault(t *testing.T) {
	r := render.New()

	res, err := r.Image(gradientPNG(t, 400, 200), true, 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	ink := inkBounds(res.Frame)
	if cx, cy := (ink.Min.X+ink.Max.X)/2, (ink.Min.Y+ink.Max.Y)/2; cx < 390 || cx > 420 || cy < 230 || cy > 250 {
		t.Fatalf("ink %v is not centred on the panel", ink)
	}
	if n := transitions(res.Frame, 240, ink.Min.X, ink.Max.X); n < 40 {
		t.Fatalf("%d transitions along the middle row, want a dither pattern", n)
	}
	assertGolden(t, "show-image-gradient-dithered", res.Frame)
}

func TestImageWithoutDitherIsThresholded(t *testing.T) {
	r := render.New()

	res, err := r.Image(gradientPNG(t, 400, 200), false, 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	if n := transitions(res.Frame, 240, 200, 600); n > 2 {
		t.Fatalf("%d transitions along the middle row, want a single hard threshold edge", n)
	}
}

func TestLargeImagesAreScaledDownToFitThePanel(t *testing.T) {
	r := render.New()

	res, err := r.Image(gradientPNG(t, 1600, 400), true, 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	if res.OverflowPx != 0 {
		t.Fatalf("OverflowPx = %d, want 0 (scaled to fit)", res.OverflowPx)
	}
	ink := inkBounds(res.Frame)
	if ink.Dx() < 780 || ink.Dy() > 200 {
		t.Fatalf("ink %v, want the image scaled to 800x200", ink)
	}
}

func TestUndecodableImageIsAnImageError(t *testing.T) {
	r := render.New()

	_, err := r.Image([]byte("not a png"), true, 800, 480)

	var imgErr *render.ImageError
	if !errors.As(err, &imgErr) {
		t.Fatalf("err = %v, want *render.ImageError", err)
	}
}
