// Package widgets draws the server-side image sources behind the
// `widget:<name>?size=WxH` Markdown image scheme: a month calendar, a
// weather card and a clock. Widgets are black line art and text (embedded
// Go fonts) on a transparent background, drawn at exactly the requested
// size so they stay crisp after 1-bit conversion.
package widgets

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/justmiles/epd/lib/providers"
	"github.com/justmiles/epd/lib/render"
)

// Options is what widgets need from the server.
type Options struct {
	// Now returns the current time in the server's configured timezone.
	// Calendar and clock draw in Now's location.
	Now func() time.Time
	// Weather returns the named weather provider instance's data. An
	// unknown instance is an error; a failing provider is reported in the
	// WeatherReport (Stale/Error) so the card can degrade visibly.
	Weather func(provider string) (WeatherReport, error)
}

// WeatherReport is one weather provider instance's cached data.
type WeatherReport struct {
	// Data is nil when the provider never fetched successfully.
	Data *providers.Weather
	// Stale is set when Data is from an earlier fetch because the latest
	// one failed; Error says why.
	Stale bool
	Error string
}

// size is a widget's pixel size.
type size struct{ W, H int }

// widget draws one widget kind.
type widget struct {
	def  size // used when the reference gives no size
	draw func(o Options, q url.Values, s size) (image.Image, error)
}

var kinds = map[string]widget{
	"calendar": {def: size{260, 220}, draw: drawCalendar},
	"clock":    {def: size{260, 120}, draw: drawClock},
	"date":     {def: size{240, 220}, draw: drawDate},
	"text":     {def: size{760, 300}, draw: drawText},
	"weather":  {def: size{300, 150}, draw: drawWeather},
}

// Names lists the widget names, sorted.
func Names() []string {
	names := make([]string, 0, len(kinds))
	for n := range kinds {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// maxSide bounds each dimension (the panel is 800x480; this leaves room
// for larger panels while refusing typos like 26000x220).
const maxSide = 2000

// Scheme returns the render.SchemeFunc for widget: images.
//
//	widget:<name>?size=WxH[&param=value...]
//
// Without size, {width=N} sets the width and the widget's default aspect
// ratio the height; without either, the widget's default size is used. A
// widget wider than the space available (e.g. a column) is scaled down to
// fit, keeping its aspect ratio.
func Scheme(o Options) render.SchemeFunc {
	return func(req render.ImageRequest) (image.Image, error) {
		name := req.URL.Opaque
		if name == "" {
			// widget://calendar or widget:/calendar parse as host/path.
			name = strings.Trim(req.URL.Host+req.URL.Path, "/")
		}
		w, ok := kinds[name]
		if !ok {
			return nil, fmt.Errorf("unknown widget %q (available: %s)", name, strings.Join(Names(), ", "))
		}
		q := req.URL.Query()
		s, err := requestedSize(q.Get("size"), req.Width, w.def)
		if err != nil {
			return nil, err
		}
		if req.MaxWidth > 0 && s.W > req.MaxWidth {
			s = size{req.MaxWidth, max(1, s.H*req.MaxWidth/s.W)}
		}
		inv, err := invertParam(q.Get("invert"))
		if err != nil {
			return nil, err
		}
		img, err := w.draw(o, q, s)
		if err != nil || !inv {
			return img, err
		}
		return invert(img), nil
	}
}

// invertParam parses the invert parameter every widget takes.
func invertParam(raw string) (bool, error) {
	switch strings.ToLower(raw) {
	case "", "false", "0", "no":
		return false, nil
	case "true", "1", "yes":
		return true, nil
	}
	return false, fmt.Errorf("invert %q: want true or false", raw)
}

// invert turns a widget (black ink on transparent) into white ink on a
// solid black block of the same size.
func invert(img image.Image) image.Image {
	b := img.Bounds()
	out := image.NewGray(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			// Ink coverage is the alpha (ink is black); draw it as white.
			_, _, _, a := img.At(x, y).RGBA()
			out.SetGray(x, y, color.Gray{Y: uint8(a >> 8)})
		}
	}
	return out
}

// requestedSize parses size=WxH, falling back to the {width=N} attribute
// and the widget default.
func requestedSize(raw string, width int, def size) (size, error) {
	if raw == "" {
		if width > 0 {
			return size{width, max(1, def.H*width/def.W)}, nil
		}
		return def, nil
	}
	ws, hs, ok := strings.Cut(strings.ToLower(raw), "x")
	w, werr := strconv.Atoi(ws)
	h, herr := strconv.Atoi(hs)
	if !ok || werr != nil || herr != nil {
		return size{}, fmt.Errorf("size %q: want WIDTHxHEIGHT in pixels, e.g. size=260x220", raw)
	}
	if w < 1 || h < 1 || w > maxSide || h > maxSide {
		return size{}, fmt.Errorf("size %q: width and height must be 1-%d pixels", raw, maxSide)
	}
	return size{w, h}, nil
}

var errNoClock = errors.New("widgets: Options.Now is not set")

func (o Options) now() (time.Time, error) {
	if o.Now == nil {
		return time.Time{}, errNoClock
	}
	return o.Now(), nil
}
