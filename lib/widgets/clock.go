package widgets

import (
	"fmt"
	"image"
	"net/url"

	"github.com/fogleman/gg"
)

// drawClock draws the current time large with the date underneath, in the
// server timezone. The panel only changes on re-render, so it shows the
// time of the last render (minutes, no seconds).
//
// Params: format=12h (default, "9:04 AM") or format=24h ("09:04").
func drawClock(o Options, q url.Values, s size) (image.Image, error) {
	now, err := o.now()
	if err != nil {
		return nil, err
	}
	var hm, suffix string
	switch q.Get("format") {
	case "", "12h":
		hm, suffix = now.Format("3:04"), now.Format("PM")
	case "24h":
		hm = now.Format("15:04")
	default:
		return nil, fmt.Errorf("clock format %q: want 12h or 24h", q.Get("format"))
	}
	date := now.Format("Monday, January 2")

	W, H := float64(s.W), float64(s.H)
	dc := gg.NewContext(s.W, s.H)
	black(dc)

	// Time takes the top ~70%, the date the rest.
	timeH := H * 0.68
	px := timeH * 0.95
	sufPx := 0.0
	for ; px > 6; px *= 0.94 {
		sufPx = px * 0.4
		setFont(dc, true, px)
		w, _ := dc.MeasureString(hm)
		if suffix != "" {
			setFont(dc, true, sufPx)
			sw, _ := dc.MeasureString(" " + suffix)
			w += sw
		}
		if w <= W-4 {
			break
		}
	}
	setFont(dc, true, px)
	tw, _ := dc.MeasureString(hm)
	total := tw
	if suffix != "" {
		setFont(dc, true, sufPx)
		sw, _ := dc.MeasureString(" " + suffix)
		total += sw
	}
	x := (W - total) / 2
	baseline := timeH*0.5 + px*0.36
	setFont(dc, true, px)
	dc.DrawString(hm, x, baseline)
	if suffix != "" {
		setFont(dc, true, sufPx)
		dc.DrawString(" "+suffix, x+tw, baseline)
	}

	fitFont(dc, false, (H-timeH)*0.7, W-4, date)
	dc.DrawStringAnchored(date, W/2, timeH+(H-timeH)/2, 0.5, 0.35)
	return dc.Image(), nil
}
