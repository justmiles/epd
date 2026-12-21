package widgets

import (
	"errors"
	"fmt"
	"image"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/fogleman/gg"
	"github.com/justmiles/epd/lib/icons"
)

// defaultWeatherProvider is the instance used without ?provider=.
const defaultWeatherProvider = "weather"

// drawWeather draws a weather card from a weather provider instance: the
// condition icon, the temperature, conditions text and today's high/low,
// with a footer giving the location and when the data was fetched. Stale
// data gets a reverse-video "stale" footer; no data at all gets a warning
// card with the provider's error.
//
// Params: provider=<instance name> (default "weather").
func drawWeather(o Options, q url.Values, s size) (image.Image, error) {
	name := q.Get("provider")
	if name == "" {
		name = defaultWeatherProvider
	}
	if o.Weather == nil {
		return nil, errors.New("weather widget: no weather providers on this server")
	}
	rep, err := o.Weather(name)
	if err != nil {
		return nil, fmt.Errorf("weather widget: %w", err)
	}
	var loc *time.Location
	if now, err := o.now(); err == nil {
		loc = now.Location()
	}

	W, H := float64(s.W), float64(s.H)
	dc := gg.NewContext(s.W, s.H)
	black(dc)
	pad := math.Max(2, math.Round(H*0.03))
	footH := math.Round(H * 0.17)
	mainH := H - footH - pad

	if rep.Data == nil {
		drawUnavailable(dc, name, rep.Error, W, H, pad)
		return dc.Image(), nil
	}
	d := rep.Data

	// Icon on the left, as large as the main area allows.
	side := math.Min(mainH-pad, W*0.36)
	if ic, err := icons.Render(d.Icon, int(side)); err == nil {
		b := ic.Bounds()
		dc.DrawImage(ic, int(pad), int(pad+(mainH-pad-float64(b.Dy()))/2))
	}

	// Temperature, conditions and high/low to its right.
	tx := pad + side + pad*2
	tw := W - tx - pad
	temp := fmt.Sprintf("%.0f%s", d.Temperature, d.Units.Temperature)
	fitFont(dc, true, mainH*0.5, tw, temp)
	dc.DrawStringAnchored(temp, tx, pad+mainH*0.27, 0, 0.35)

	fitFont(dc, false, mainH*0.2, tw, d.Conditions)
	dc.DrawStringAnchored(ellipsize(dc, d.Conditions, tw), tx, pad+mainH*0.62, 0, 0.35)

	hl := fmt.Sprintf("H %.0f°  L %.0f°", d.High, d.Low)
	fitFont(dc, false, mainH*0.17, tw, hl)
	dc.DrawStringAnchored(hl, tx, pad+mainH*0.86, 0, 0.35)

	// Footer: location and fetch time; reversed when stale.
	fy := H - footH
	updated := ""
	if t, err := time.Parse(time.RFC3339, d.UpdatedAt); err == nil {
		if loc != nil {
			t = t.In(loc)
		}
		updated = t.Format("3:04 PM")
	}
	setFont(dc, false, footH*0.62)
	if rep.Stale {
		dc.DrawRectangle(0, fy, W, footH)
		dc.Fill()
		white(dc)
		msg := "Stale"
		if updated != "" {
			msg += " - updated " + updated
		}
		dc.DrawStringAnchored(ellipsize(dc, msg, W-2*pad), W/2, fy+footH/2, 0.5, 0.35)
		return dc.Image(), nil
	}
	dc.SetLineWidth(1)
	dc.DrawLine(0, fy+0.5, W, fy+0.5)
	dc.Stroke()
	right := ""
	if updated != "" {
		right = "updated " + updated
	}
	rw, _ := dc.MeasureString(right)
	dc.DrawStringAnchored(ellipsize(dc, d.Location, W-3*pad-rw), pad, fy+footH/2+1, 0, 0.35)
	dc.DrawStringAnchored(right, W-pad, fy+footH/2+1, 1, 0.35)
	return dc.Image(), nil
}

// drawUnavailable is the card for a provider that never fetched: a
// warning icon, a headline and as much of the error as fits.
func drawUnavailable(dc *gg.Context, name, errMsg string, W, H, pad float64) {
	dc.SetLineWidth(math.Max(1, H/60))
	dc.DrawRectangle(1, 1, W-2, H-2)
	dc.Stroke()

	side := math.Min(H*0.4, W*0.25)
	if ic, err := icons.Render("warning", int(side)); err == nil {
		dc.DrawImage(ic, int(pad*3), int(pad*3))
	}
	tx := pad*3 + side + pad*3
	head := "Weather unavailable"
	fitFont(dc, true, H*0.16, W-tx-pad*3, head)
	dc.DrawStringAnchored(head, tx, pad*3+side*0.3, 0, 0.35)
	sub := fmt.Sprintf("provider %q", name)
	fitFont(dc, false, H*0.11, W-tx-pad*3, sub)
	dc.DrawStringAnchored(sub, tx, pad*3+side*0.75, 0, 0.35)

	if errMsg == "" {
		errMsg = "no data yet"
	}
	px := H * 0.1
	setFont(dc, false, px)
	top := pad*3 + side + pad*2
	maxLines := int((H - top - pad*2) / (px * 1.2))
	lines := dc.WordWrap(errMsg, W-pad*6)
	if len(lines) > maxLines && maxLines > 0 {
		lines = lines[:maxLines]
		lines[maxLines-1] = ellipsize(dc, lines[maxLines-1]+" ...", W-pad*6)
	}
	for i, l := range lines {
		if i >= maxLines {
			break
		}
		dc.DrawString(strings.TrimSpace(l), pad*3, top+px*(1.2*float64(i)+0.9))
	}
}
