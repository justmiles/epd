package widgets_test

import (
	"bytes"
	"flag"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/panel"
	"github.com/justmiles/epd/lib/render"
	"github.com/justmiles/epd/lib/widgets"
)

// update regenerates golden images: go test ./lib/widgets -update
var update = flag.Bool("update", false, "rewrite golden images in testdata/golden")

// chicago is the configured server timezone in these tests.
var chicago = mustLoad("America/Chicago")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// fixedNow is Friday 2 January 2026, 09:04:05 in Chicago (15:04:05 UTC).
var fixedNow = time.Date(2026, time.January, 2, 15, 4, 5, 0, time.UTC)

func options() widgets.Options {
	return widgets.Options{
		Now: func() time.Time { return fixedNow.In(chicago) },
	}
}

// renderMD renders Markdown at panel size with the widget: scheme.
func renderMD(t *testing.T, o widgets.Options, md string) (*render.Result, error) {
	t.Helper()
	r := render.New(render.WithScheme("widget", widgets.Scheme(o)))
	return r.Markdown(md, 800, 480)
}

func mustRender(t *testing.T, o widgets.Options, md string) *panel.Frame {
	t.Helper()
	res, err := renderMD(t, o, md)
	if err != nil {
		t.Fatalf("render %q: %v", md, err)
	}
	return res.Frame
}

// assertGolden compares a frame with testdata/golden/<name>.png. With
// -update it rewrites the golden instead. On mismatch the actual frame is
// written next to the golden as <name>.actual.png (gitignored).
func assertGolden(t *testing.T, name string, f *panel.Frame) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name+".png")
	var buf bytes.Buffer
	if err := png.Encode(&buf, f.Image()); err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden %s missing (run with -update to create): %v", path, err)
	}
	want, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(panel.FromImage(want, f.Width, f.Height).Bits, f.Bits) {
		actual := filepath.Join("testdata", "golden", name+".actual.png")
		_ = os.WriteFile(actual, buf.Bytes(), 0o644)
		t.Fatalf("frame differs from golden %s; actual written to %s (rerun with -update if the change is intended)", path, actual)
	}
}

// inkBounds returns the bounding box of black pixels.
func inkBounds(f *panel.Frame) image.Rectangle {
	r := image.Rectangle{}
	for y := 0; y < f.Height; y++ {
		for x := 0; x < f.Width; x++ {
			if f.Black(x, y) {
				r = r.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return r
}

func TestCalendarDrawsTheMonthAtTheRequestedSize(t *testing.T) {
	f := mustRender(t, options(), "![](widget:calendar?size=260x220)")

	ink := inkBounds(f)
	if ink.Dx() > 260 || ink.Dy() > 220 || ink.Dx() < 200 || ink.Dy() < 150 {
		t.Fatalf("calendar ink spans %v, want about 260x220", ink)
	}
	assertGolden(t, "calendar-260x220", f)
}

func TestClockShowsTheTimeAndDate(t *testing.T) {
	f := mustRender(t, options(), "![](widget:clock?size=260x120)")
	assertGolden(t, "clock-260x120", f)
}

func TestClock24HourFormat(t *testing.T) {
	o := options()
	o.Now = func() time.Time { return fixedNow.Add(8 * time.Hour).In(chicago) } // 17:04 local
	f := mustRender(t, o, "![](widget:clock?size=260x120&format=24h)")
	assertGolden(t, "clock-24h", f)
}
