// Package icons is the bundled icon set behind the `icon:<name>` Markdown
// image scheme: weather conditions, status symbols and arrows, rasterized
// from embedded SVGs as black on a transparent background.
//
// Weather names follow the Dark Sky / Pirate Weather vocabulary so weather
// providers can map conditions onto them directly. The weather SVGs are Font
// Awesome Free 5.15.1 (CC BY 4.0, attribution kept in each file).
package icons

import (
	"bytes"
	"embed"
	"fmt"
	"image"
	"image/color"
	"slices"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

//go:embed svg/*.svg
var files embed.FS

// sources maps each public icon name to its SVG file.
var sources = map[string]string{
	// Weather.
	"clear-day":           "fa-sun",
	"clear-night":         "fa-moon",
	"partly-cloudy-day":   "fa-cloud-sun",
	"partly-cloudy-night": "fa-cloud-moon",
	"cloudy":              "fa-cloud",
	"fog":                 "fa-smog",
	"drizzle":             "fa-cloud-rain",
	"rain":                "fa-cloud-rain",
	"showers-day":         "fa-cloud-sun-rain",
	"showers-night":       "fa-cloud-moon-rain",
	"sleet":               "fa-snowflake",
	"snow":                "fa-snowflake",
	"thunderstorm":        "fa-poo-storm",
	// Status.
	"check":   "check",
	"cross":   "cross",
	"warning": "warning",
	"info":    "info",
	// Arrows.
	"arrow-up":    "arrow-up",
	"arrow-down":  "arrow-down",
	"arrow-left":  "arrow-left",
	"arrow-right": "arrow-right",
}

// Names lists every icon name, sorted.
func Names() []string {
	names := make([]string, 0, len(sources))
	for n := range sources {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// UnknownError reports an icon name that is not in the set.
type UnknownError struct{ Name string }

func (e *UnknownError) Error() string {
	return fmt.Sprintf("unknown icon %q (available: %v)", e.Name, Names())
}

// Render rasterizes the named icon at the given width; the height follows
// the icon's aspect ratio. Pixels are black with antialiased alpha edges on
// a transparent background.
func Render(name string, width int) (image.Image, error) {
	file, ok := sources[name]
	if !ok {
		return nil, &UnknownError{Name: name}
	}
	if width <= 0 {
		return nil, fmt.Errorf("icon %q: width must be positive", name)
	}
	data, err := files.ReadFile("svg/" + file + ".svg")
	if err != nil {
		return nil, err
	}
	icon, err := oksvg.ReadIconStream(bytes.NewReader(data), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, fmt.Errorf("icon %q: %w", name, err)
	}
	height := max(1, int(float64(width)*icon.ViewBox.H/icon.ViewBox.W+0.5))
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	scanner := rasterx.NewScannerGV(width, height, img, img.Bounds())
	raster := rasterx.NewDasher(width, height, scanner)
	raster.SetColor(color.Black)
	icon.SetTarget(0, 0, float64(width), float64(height))
	icon.Draw(raster, 1.0)
	return img, nil
}
