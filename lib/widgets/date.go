package widgets

import (
	"image"
	"net/url"

	"github.com/fogleman/gg"
)

// drawDate draws today's date as a large block, the v1 dashboard look:
// the weekday, the day of the month very large, then "January 2026" with
// a rule underneath. Drawn in the server timezone.
func drawDate(o Options, _ url.Values, s size) (image.Image, error) {
	now, err := o.now()
	if err != nil {
		return nil, err
	}
	W, H := float64(s.W), float64(s.H)
	dc := gg.NewContext(s.W, s.H)
	black(dc)

	// Rows: weekday 22%, day 46%, month+year 22%, rule and margin below.
	weekday, day, month := now.Format("Monday"), now.Format("02"), now.Format("January 2006")
	fitFont(dc, false, H*0.19, W-8, weekday)
	dc.DrawStringAnchored(weekday, W/2, H*0.11, 0.5, 0.35)
	fitFont(dc, true, H*0.46, W-8, day)
	dc.DrawStringAnchored(day, W/2, H*0.45, 0.5, 0.35)
	fitFont(dc, false, H*0.19, W-8, month)
	dc.DrawStringAnchored(month, W/2, H*0.80, 0.5, 0.35)

	lw := max(1, H/110)
	dc.SetLineWidth(lw)
	dc.DrawLine(W*0.04, H*0.94, W*0.96, H*0.94)
	dc.Stroke()
	return dc.Image(), nil
}
