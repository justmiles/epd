package widgets

import (
	"errors"
	"image"
	"net/url"
	"strings"

	"github.com/fogleman/gg"
)

// drawText draws a short message as large as fits, word-wrapped and
// centered: the large-text notice. Markdown body text has one size, so
// this is the way to put a headline-sized message on the panel.
//
// Params: text (required; URL-encode it, e.g. {{ urlquery $msg }}),
// bold=false for the regular face (default bold).
func drawText(_ Options, q url.Values, s size) (image.Image, error) {
	text := strings.TrimSpace(q.Get("text"))
	if text == "" {
		return nil, errors.New("text widget: the text parameter is required")
	}
	isBold := q.Get("bold") != "false"
	W, H := float64(s.W), float64(s.H)
	dc := gg.NewContext(s.W, s.H)
	black(dc)

	const spacing = 1.15
	maxW, maxH := W-8, H-8
	px := H
	var lines []string
	for ; px > 6; px *= 0.94 {
		setFont(dc, isBold, px)
		lines = dc.WordWrap(text, maxW)
		widest := 0.0
		for _, l := range lines {
			if w, _ := dc.MeasureString(l); w > widest {
				widest = w
			}
		}
		if widest <= maxW && float64(len(lines))*px*spacing <= maxH {
			break
		}
	}
	setFont(dc, isBold, px)
	lineH := px * spacing
	top := (H - float64(len(lines))*lineH) / 2
	for i, l := range lines {
		dc.DrawStringAnchored(l, W/2, top+lineH*(float64(i)+0.5), 0.5, 0.35)
	}
	return dc.Image(), nil
}
