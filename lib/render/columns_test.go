package render_test

import (
	"image"
	"strings"
	"testing"

	"github.com/justmiles/epd/lib/panel"
	"github.com/justmiles/epd/lib/render"
)

// inkIn returns the bounding box of black pixels inside r.
func inkIn(f *panel.Frame, r image.Rectangle) image.Rectangle {
	out := image.Rectangle{}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if f.Black(x, y) {
				out = out.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return out
}

func TestGoldenColumnsRenderSideBySideWithNestedMarkdown(t *testing.T) {
	r := render.New()
	md := `# Today

:::columns 2fr 1fr
:::col
## Tasks
- Ship ticket 04
- Review columns

![done](icon:check){width=32} two done
:::col
| Day | Hi |
|-----|----|
| Mon | 41 |
| Tue | 38 |

![sun](icon:clear-day){width=64}
:::

Footer line
`
	res, err := r.Markdown(md, 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	// The right column (x >= 2/3 of the width) has content level with the
	// top of the left column, i.e. the columns sit side by side.
	left := inkIn(res.Frame, image.Rect(0, 30, 500, 480))
	right := inkIn(res.Frame, image.Rect(540, 30, 800, 480))
	if right.Empty() || left.Empty() {
		t.Fatalf("left ink %v, right ink %v: want content in both columns", left, right)
	}
	if d := right.Min.Y - left.Min.Y; d < -20 || d > 20 {
		t.Fatalf("right column starts at y=%d, left at y=%d: want side by side", right.Min.Y, left.Min.Y)
	}
	assertGolden(t, "columns-2fr-1fr", res.Frame)
}

func TestColumnsUseFractionalWidths(t *testing.T) {
	r := render.New()
	md := ":::columns 3fr 1fr\n:::col\n![a](icon:cross){width=16}\n:::col\n![b](icon:check){width=16}\n:::\n"

	res, err := r.Markdown(md, 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	// 800px, one 16px gutter: the 3fr column is 588px, so the second
	// column starts at 604.
	second := inkIn(res.Frame, image.Rect(400, 0, 800, 480))
	if second.Min.X < 600 || second.Min.X > 610 {
		t.Fatalf("second column ink starts at x=%d, want about 604", second.Min.X)
	}
}

func TestColumnsGapSetsTheSpaceBetweenColumns(t *testing.T) {
	r := render.New()
	md := ":::columns 256fr 543fr gap=1\n:::col invert\nleft\n:::col\n![b](icon:check){width=16}\n:::\n"

	res, err := r.Markdown(md, 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	// 800px, one 1px gap: the inverted column fills x 0..255, x=256 stays
	// white and the second column starts at 257.
	if !res.Frame.Black(255, 470) || res.Frame.Black(256, 470) {
		t.Fatalf("want black through x=255 and a 1px white gap at x=256")
	}
	second := inkIn(res.Frame, image.Rect(256, 0, 800, 480))
	if second.Min.X < 257 || second.Min.X > 260 { // icon art has ~2px padding
		t.Fatalf("second column ink starts at x=%d, want about 257", second.Min.X)
	}
}

func TestColumnsDefaultToEqualWidths(t *testing.T) {
	r := render.New()
	md := ":::columns\n:::col\n![a](icon:cross){width=16}\n:::col\n![b](icon:check){width=16}\n:::\n"

	res, err := r.Markdown(md, 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	second := inkIn(res.Frame, image.Rect(100, 0, 800, 480))
	if second.Min.X < 405 || second.Min.X > 415 {
		t.Fatalf("second column ink starts at x=%d, want about 408", second.Min.X)
	}
}

func TestOverflowIsDetectedWhenAnyColumnIsTooTall(t *testing.T) {
	r := render.New()
	md := ":::columns 1fr 1fr\n:::col\nshort\n:::col\n" + strings.Repeat("- line\n", 60) + ":::\n"

	res, err := r.Markdown(md, 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	if res.OverflowPx <= 0 {
		t.Fatalf("OverflowPx = %d, want > 0 for a column taller than the panel", res.OverflowPx)
	}
}

func TestTableHeaderTextIsRendered(t *testing.T) {
	r := render.New()

	res, err := r.Markdown("| Day | Hi |\n|-----|----|\n| Mon | 41 |\n", 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	// Rows are 28px (2 x 14pt). With the header drawn, "Mon" sits in the
	// second row and "Day" in the first.
	ink := inkBounds(res.Frame)
	if ink.Min.Y > 28 || ink.Max.Y < 34 {
		t.Fatalf("table ink spans y %d-%d, want a header row and a body row", ink.Min.Y, ink.Max.Y)
	}
}

func TestAnInvertedColumnIsSolidBlackToThePageBottomWithWhiteContent(t *testing.T) {
	r := render.New()
	md := ":::columns 1fr 3fr\n:::col invert\n# Hi\n\nside text\n:::col\nmain\n:::\n"

	res, err := r.Markdown(md, 800, 480)
	if err != nil {
		t.Fatal(err)
	}
	if res.OverflowPx != 0 {
		t.Fatalf("OverflowPx = %d: an inverted column must not make the page taller", res.OverflowPx)
	}

	// Column 1 is (800-16)/4 = 196px wide. Below its content and down to the
	// last row it is solid black; its text is white (some white pixels in
	// the top rows); the other column stays white.
	f := res.Frame
	for _, p := range []image.Point{{0, 0}, {195, 0}, {100, 200}, {0, 479}, {195, 479}} {
		if !f.Black(p.X, p.Y) {
			t.Fatalf("pixel %v in the inverted column is white, want black", p)
		}
	}
	white := 0
	for y := 0; y < 60; y++ {
		for x := 0; x < 196; x++ {
			if !f.Black(x, y) {
				white++
			}
		}
	}
	if white < 20 {
		t.Fatalf("%d white pixels in the inverted column's text area, want white text", white)
	}
	if ink := inkIn(f, image.Rect(212, 60, 800, 480)); !ink.Empty() {
		t.Fatalf("ink %v below the other column's text, want white", ink)
	}
}

func TestOverflowIsDetectedForTallImages(t *testing.T) {
	r := render.New()
	md := ":::columns\n:::col\n![tall](" + dataURI(gradientPNG(t, 20, 600)) + ")\n:::col\nside\n:::\n"

	res, err := r.Markdown(md, 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	if res.OverflowPx < 120 {
		t.Fatalf("OverflowPx = %d, want >= 120 for a 600px image on a 480px panel", res.OverflowPx)
	}
}
