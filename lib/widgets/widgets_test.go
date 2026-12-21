package widgets_test

import (
	"bytes"
	"errors"
	"flag"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/panel"
	"github.com/justmiles/epd/lib/providers"
	"github.com/justmiles/epd/lib/render"
	"github.com/justmiles/epd/lib/widgets"
)

// update regenerates golden images: go test ./lib/widgets -update
var update = flag.Bool("update", false, "rewrite golden images in testdata/golden")

// chicago is the configured server timezone in these tests.
var chicago = mustLoad("America/Chicago")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// fixedNow is Friday 2 January 2026, 09:04:05 in Chicago (15:04:05 UTC).
var fixedNow = time.Date(2026, time.January, 2, 15, 4, 5, 0, time.UTC)

func options() widgets.Options {
	return widgets.Options{
		Now: func() time.Time { return fixedNow.In(chicago) },
	}
}

// renderMD renders Markdown at panel size with the widget: scheme.
func renderMD(t *testing.T, o widgets.Options, md string) (*render.Result, error) {
	t.Helper()
	r := render.New(render.WithScheme("widget", widgets.Scheme(o)))
	return r.Markdown(md, 800, 480)
}

func mustRender(t *testing.T, o widgets.Options, md string) *panel.Frame {
	t.Helper()
	res, err := renderMD(t, o, md)
	if err != nil {
		t.Fatalf("render %q: %v", md, err)
	}
	return res.Frame
}

// assertGolden compares a frame with testdata/golden/<name>.png. With
// -update it rewrites the golden instead. On mismatch the actual frame is
// written next to the golden as <name>.actual.png (gitignored).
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

func TestCalendarDrawsTheMonthAtTheRequestedSize(t *testing.T) {
	f := mustRender(t, options(), "![](widget:calendar?size=260x220)")

	ink := inkBounds(f)
	if ink.Dx() > 260 || ink.Dy() > 220 || ink.Dx() < 200 || ink.Dy() < 150 {
		t.Fatalf("calendar ink spans %v, want about 260x220", ink)
	}
	assertGolden(t, "calendar-260x220", f)
}

// chicagoMorning is a clear Chicago morning as the weather provider
// normalizes it.
var chicagoMorning = providers.Weather{
	Temperature: 39.3, FeelsLike: 34.2, High: 42.9, Low: 29.6, Humidity: 72,
	WindSpeed: 2.9, WindDirection: 135, Conditions: "Clear", Icon: "clear-day", IsDay: true,
	Units: providers.WeatherUnits{Temperature: "°F", WindSpeed: "mph"}, Location: "Chicago",
	UpdatedAt: "2026-01-02T09:00:00-06:00",
}

// weatherFrom serves reports by provider name; others are unknown.
func weatherFrom(reports map[string]widgets.WeatherReport) func(string) (widgets.WeatherReport, error) {
	return func(name string) (widgets.WeatherReport, error) {
		r, ok := reports[name]
		if !ok {
			return widgets.WeatherReport{}, &providers.NotFoundError{Name: name}
		}
		return r, nil
	}
}

func TestWeatherCardFromTheDefaultProvider(t *testing.T) {
	o := options()
	o.Weather = weatherFrom(map[string]widgets.WeatherReport{"weather": {Data: &chicagoMorning}})
	f := mustRender(t, o, "![](widget:weather?size=300x150)")
	assertGolden(t, "weather-300x150", f)
}

func TestWeatherCardFromANamedProvider(t *testing.T) {
	rainy := chicagoMorning
	rainy.Temperature, rainy.Conditions, rainy.Icon, rainy.Location = 12, "Light rain", "rain", "Paris"
	rainy.Units.Temperature = "°C"
	o := options()
	o.Weather = weatherFrom(map[string]widgets.WeatherReport{
		"weather": {Data: &chicagoMorning},
		"paris":   {Data: &rainy},
	})
	f := mustRender(t, o, "![](widget:weather?provider=paris&size=300x150)")
	assertGolden(t, "weather-named", f)
}

func TestWeatherCardMarksStaleData(t *testing.T) {
	o := options()
	o.Weather = weatherFrom(map[string]widgets.WeatherReport{
		"weather": {Data: &chicagoMorning, Stale: true, Error: "open-meteo: 503 Service Unavailable"},
	})
	f := mustRender(t, o, "![](widget:weather?size=300x150)")
	assertGolden(t, "weather-stale", f)
}

func TestWeatherCardWithoutDataSaysSo(t *testing.T) {
	o := options()
	o.Weather = weatherFrom(map[string]widgets.WeatherReport{
		"weather": {Error: "open-meteo: dial tcp: connection refused"},
	})
	f := mustRender(t, o, "![](widget:weather?size=300x150)")
	assertGolden(t, "weather-unavailable", f)
}

func TestWeatherFromAnUnknownProviderIsAnError(t *testing.T) {
	o := options()
	o.Weather = weatherFrom(nil)
	_, err := renderMD(t, o, "![](widget:weather?provider=nope)")
	var imgErr *render.ImageError
	if !errors.As(err, &imgErr) || !strings.Contains(err.Error(), `"nope"`) {
		t.Fatalf("err = %v, want an image error naming provider \"nope\"", err)
	}
}

func TestBadWidgetReferencesAreClearImageErrors(t *testing.T) {
	cases := map[string]string{
		"widget:calender":                `unknown widget "calender" (available: calendar, clock, date, text, weather)`,
		"widget:text?size=200x100":       `text widget: the text parameter is required`,
		"widget:date?invert=maybe":       `invert "maybe": want true or false`,
		"widget:calendar?size=260":       `size "260": want WIDTHxHEIGHT`,
		"widget:calendar?size=axb":       `size "axb": want WIDTHxHEIGHT`,
		"widget:calendar?size=0x220":     `size "0x220": width and height must be 1-2000 pixels`,
		"widget:calendar?size=26000x220": `size "26000x220": width and height must be 1-2000 pixels`,
		"widget:calendar?start=tuesday":  `calendar start "tuesday"`,
		"widget:clock?format=13h":        `clock format "13h"`,
	}
	for ref, want := range cases {
		t.Run(ref, func(t *testing.T) {
			_, err := renderMD(t, options(), "![]("+ref+")")
			var imgErr *render.ImageError
			if !errors.As(err, &imgErr) || !strings.Contains(err.Error(), want) {
				t.Fatalf("err = %v, want an image error containing %q", err, want)
			}
		})
	}
}

func TestWidgetsComposeInsideColumns(t *testing.T) {
	o := options()
	o.Weather = weatherFrom(map[string]widgets.WeatherReport{"weather": {Data: &chicagoMorning}})
	md := `:::columns 1fr 1fr
:::col
![](widget:calendar?size=260x220)
:::col
![](widget:clock?size=260x120)

![](widget:weather?size=500x150)
:::
`
	f := mustRender(t, o, md)
	// The weather card asked for more than its column; it is scaled to fit.
	if ink := inkBounds(f); ink.Max.X > 800 || ink.Dx() < 600 {
		t.Fatalf("ink spans %v, want both columns used within the panel", ink)
	}
	assertGolden(t, "columns", f)
}

func TestClockShowsTheTimeAndDate(t *testing.T) {
	f := mustRender(t, options(), "![](widget:clock?size=260x120)")
	assertGolden(t, "clock-260x120", f)
}

func TestDateShowsWeekdayDayAndMonthLarge(t *testing.T) {
	f := mustRender(t, options(), "![](widget:date?size=240x220)")

	ink := inkBounds(f)
	if ink.Dx() > 240 || ink.Dy() > 220 || ink.Dy() < 150 {
		t.Fatalf("date ink spans %v, want most of 240x220", ink)
	}
	assertGolden(t, "date-240x220", f)
}

func TestInvertDrawsAnyWidgetWhiteOnBlack(t *testing.T) {
	f := mustRender(t, options(), "![](widget:date?size=240x220&invert=true)")

	// The page is white; the inverted widget is a solid black block of
	// exactly its size with white text inside.
	ink := inkBounds(f)
	if ink.Dx() != 240 || ink.Dy() != 220 {
		t.Fatalf("inverted widget spans %v, want exactly 240x220", ink)
	}
	if !f.Black(ink.Min.X+1, ink.Min.Y+1) || !f.Black(ink.Max.X-2, ink.Max.Y-2) {
		t.Fatal("corners of the inverted widget should be black")
	}
	white := 0
	for y := ink.Min.Y; y < ink.Max.Y; y++ {
		for x := ink.Min.X; x < ink.Max.X; x++ {
			if !f.Black(x, y) {
				white++
			}
		}
	}
	if white < 2000 {
		t.Fatalf("only %d white pixels inside the block, want the date drawn in white", white)
	}
	assertGolden(t, "date-inverted", f)
}

func TestTextIsDrawnAsLargeAsFitsWrappingWords(t *testing.T) {
	f := mustRender(t, options(), "![](widget:text?size=760x300&text=Back+at+2pm+%28lunch%29)")

	ink := inkBounds(f)
	if ink.Dx() < 500 || ink.Dy() < 150 || ink.Dx() > 760 || ink.Dy() > 300 {
		t.Fatalf("text ink spans %v, want it to fill most of 760x300", ink)
	}
	assertGolden(t, "text-760x300", f)
}

func TestClock24HourFormat(t *testing.T) {
	o := options()
	o.Now = func() time.Time { return fixedNow.Add(8 * time.Hour).In(chicago) } // 17:04 local
	f := mustRender(t, o, "![](widget:clock?size=260x120&format=24h)")
	assertGolden(t, "clock-24h", f)
}
