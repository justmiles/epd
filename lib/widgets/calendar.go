package widgets

import (
	"fmt"
	"image"
	"net/url"
	"strconv"
	"time"

	"github.com/fogleman/gg"
)

// drawCalendar draws a month grid for the current month: a "January 2026"
// title, weekday initials, and the days with today in reverse video.
//
// Params: start=sunday (default) or start=monday.
func drawCalendar(o Options, q url.Values, s size) (image.Image, error) {
	now, err := o.now()
	if err != nil {
		return nil, err
	}
	first := time.Monday - 1 // Sunday
	switch q.Get("start") {
	case "", "sunday", "sun":
	case "monday", "mon":
		first = time.Monday
	default:
		return nil, fmt.Errorf("calendar start %q: want sunday or monday", q.Get("start"))
	}

	W, H := float64(s.W), float64(s.H)
	dc := gg.NewContext(s.W, s.H)
	black(dc)

	y0, m, today := now.Date()
	start := time.Date(y0, m, 1, 0, 0, 0, 0, now.Location())
	days := start.AddDate(0, 1, -1).Day()
	lead := (int(start.Weekday()) - int(first) + 7) % 7
	weeks := (lead + days + 6) / 7

	// Rows: title (1.4 units), weekday names (1), weeks (1 each).
	unit := H / (2.4 + float64(weeks))
	cellW := W / 7

	// Title.
	title := now.Format("January 2006")
	fitFont(dc, true, unit*0.85, W-4, title)
	dc.DrawStringAnchored(title, W/2, unit*0.65, 0.5, 0.5)

	// Weekday initials, then a rule under them.
	rowTop := unit * 1.4
	px := min(unit*0.55, cellW*0.5)
	setFont(dc, true, px)
	for i := range 7 {
		name := time.Weekday((int(first) + i) % 7).String()[:2]
		dc.DrawStringAnchored(name, cellW*(float64(i)+0.5), rowTop+unit/2, 0.5, 0.35)
	}
	dc.SetLineWidth(max(1, unit/16))
	dc.DrawLine(2, rowTop+unit, W-2, rowTop+unit)
	dc.Stroke()

	// Days.
	gridTop := rowTop + unit
	setFont(dc, false, min(unit*0.6, cellW*0.5))
	for d := 1; d <= days; d++ {
		i := lead + d - 1
		cx := cellW * (float64(i%7) + 0.5)
		cy := gridTop + unit*(float64(i/7)+0.5)
		label := strconv.Itoa(d)
		if d == today {
			dc.DrawRectangle(cx-cellW/2+1, cy-unit/2+1, cellW-2, unit-2)
			dc.Fill()
			white(dc)
			dc.DrawStringAnchored(label, cx, cy, 0.5, 0.35)
			black(dc)
			continue
		}
		dc.DrawStringAnchored(label, cx, cy, 0.5, 0.35)
	}
	return dc.Image(), nil
}
