package render_test

import (
	"bytes"
	"flag"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/justmiles/epd/lib/panel"
)

// update regenerates golden images: go test ./lib/render -run Golden -update
var update = flag.Bool("update", false, "rewrite golden images in testdata/golden")

// assertGolden compares a frame with testdata/golden/<name>.png. With
// -update it rewrites the golden instead. On mismatch the actual frame is
// written next to the golden as <name>.actual.png (gitignored) for review.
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
