package display_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/justmiles/epd/lib/display"
	"github.com/justmiles/epd/lib/panel"
)

func pngOf(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func countBlack(f *panel.Frame) int {
	n := 0
	for y := 0; y < f.Height; y++ {
		for x := 0; x < f.Width; x++ {
			if f.Black(x, y) {
				n++
			}
		}
	}
	return n
}

func TestDisplayImageScalesToPanelSize(t *testing.T) {
	fake := panel.NewFake(40, 24)
	d := display.NewLocalDisplayWithPanel(fake)

	if err := d.DisplayImage(pngOf(t, 10, 6, color.Black)); err != nil {
		t.Fatal(err)
	}

	got := fake.Last()
	if got == nil || got.Width != 40 || got.Height != 24 {
		t.Fatalf("frame = %+v, want 40x24", got)
	}
	if n := countBlack(got); n != 40*24 {
		t.Fatalf("black pixels = %d, want all %d", n, 40*24)
	}
}

func TestDisplayTextDrawsSomeInkOnPanelSizedFrame(t *testing.T) {
	fake := panel.NewFake(200, 120)
	d := display.NewLocalDisplayWithPanel(fake)

	if err := d.DisplayText("hi"); err != nil {
		t.Fatal(err)
	}

	got := fake.Last()
	if got == nil || got.Width != 200 || got.Height != 120 {
		t.Fatalf("frame = %+v, want 200x120", got)
	}
	if n := countBlack(got); n == 0 || n == 200*120 {
		t.Fatalf("black pixels = %d, want some text ink on white", n)
	}
}

func TestClearAndSleepReachThePanel(t *testing.T) {
	fake := panel.NewFake(8, 8)
	d := display.NewLocalDisplayWithPanel(fake)

	if err := d.Clear(); err != nil {
		t.Fatal(err)
	}
	if err := d.Sleep(); err != nil {
		t.Fatal(err)
	}

	if len(fake.Writes()) != 1 || countBlack(fake.Last()) != 0 {
		t.Fatalf("expected one white clear frame, got %d writes", len(fake.Writes()))
	}
	if !fake.Asleep() {
		t.Fatal("expected panel asleep")
	}
}
