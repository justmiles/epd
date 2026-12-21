package widgets

import (
	"math"
	"sync"

	"github.com/fogleman/gg"
	"github.com/golang/freetype/truetype"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

var (
	fontsOnce sync.Once
	regular   *truetype.Font
	bold      *truetype.Font
)

func mustParse(ttf []byte) *truetype.Font {
	f, err := truetype.Parse(ttf)
	if err != nil {
		panic("widgets: parse embedded font: " + err.Error()) // compiled in
	}
	return f
}

// setFont selects the regular or bold embedded Go font at px pixels.
func setFont(dc *gg.Context, isBold bool, px float64) {
	fontsOnce.Do(func() {
		regular, bold = mustParse(goregular.TTF), mustParse(gobold.TTF)
	})
	f := regular
	if isBold {
		f = bold
	}
	dc.SetFontFace(truetype.NewFace(f, &truetype.Options{Size: max(1, px)}))
}

// fitFont sets the largest font size up to px at which s fits in maxW
// pixels, and returns that size.
func fitFont(dc *gg.Context, isBold bool, px, maxW float64, s string) float64 {
	for ; px > 6; px *= 0.92 {
		setFont(dc, isBold, px)
		if w, _ := dc.MeasureString(s); w <= maxW {
			return px
		}
	}
	setFont(dc, isBold, 6)
	return 6
}

// ellipsize shortens s with "..." until it fits in maxW at the current font.
func ellipsize(dc *gg.Context, s string, maxW float64) string {
	if w, _ := dc.MeasureString(s); w <= maxW {
		return s
	}
	r := []rune(s)
	for len(r) > 0 {
		r = r[:len(r)-1]
		if w, _ := dc.MeasureString(string(r) + "..."); w <= maxW {
			return string(r) + "..."
		}
	}
	return ""
}

// rule draws the horizontal separator every widget uses: inset 4% from each
// side and a whole number of pixels thick (2 px at the usual ~256 px widths),
// on a pixel row so 1-bit conversion keeps it crisp. y is its top edge.
func rule(dc *gg.Context, W, y float64) {
	lw := math.Max(1, math.Round(W/128))
	y = math.Round(y)
	dc.DrawRectangle(math.Round(W*0.04), y, math.Round(W*0.92), lw)
	dc.Fill()
}

func black(dc *gg.Context) { dc.SetRGB(0, 0, 0) }
func white(dc *gg.Context) { dc.SetRGB(1, 1, 1) }
