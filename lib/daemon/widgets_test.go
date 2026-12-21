package daemon_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/justmiles/epd/lib/panel"
	"github.com/justmiles/epd/lib/providers"
	"github.com/justmiles/epd/lib/render"
	"github.com/justmiles/epd/lib/widgets"
)

// widgetFrame renders md with lib/widgets directly, the clock fixed at t:
// the oracle for what the server should draw.
func widgetFrame(t *testing.T, md string, at time.Time) *panel.Frame {
	t.Helper()
	return widgetFrameWith(t, md, widgets.Options{Now: func() time.Time { return at }})
}

func widgetFrameWith(t *testing.T, md string, o widgets.Options) *panel.Frame {
	t.Helper()
	r := render.New(render.WithScheme("widget", widgets.Scheme(o)))
	res, err := r.Markdown(md, 800, 480)
	if err != nil {
		t.Fatal(err)
	}
	return res.Frame
}

func TestWidgetsDrawInTheConfiguredTimezone(t *testing.T) {
	h := daemontest.New(t)
	if resp, _ := setSettings(t, h, map[string]any{"timezone": "America/Chicago"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("set timezone: status %d, body %s", resp.StatusCode, resp.Body)
	}
	chicago, _ := time.LoadLocation("America/Chicago")
	md := "![](widget:clock?size=260x120)\n\n![](widget:calendar?size=260x220)"

	got := push(t, h, map[string]any{"template": md})

	if !sameFrame(got, widgetFrame(t, md, daemontest.Epoch.In(chicago))) {
		t.Fatal("clock/calendar should show 09:04 on 2 January in America/Chicago")
	}
}

func TestWeatherWidgetReadsTheNamedWeatherProvider(t *testing.T) {
	up := newWeatherUpstreams(t)
	h := daemontest.New(t, daemontest.WithProviderEndpoints(up.endpoints), daemontest.WithMinInterval(time.Second))
	mustSetProvider(t, h, "home", map[string]any{
		"type":   "weather",
		"config": map[string]any{"location": "Chicago", "country": "US", "units": "imperial"},
	})
	md := "![](widget:weather?provider=home&size=300x150)"

	if resp, _ := setSettings(t, h, map[string]any{"timezone": "America/Chicago"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("set timezone: status %d, body %s", resp.StatusCode, resp.Body)
	}
	chicago, _ := time.LoadLocation("America/Chicago")

	fresh := push(t, h, map[string]any{"template": md})

	// The fixture morning, as the provider should normalize it.
	want := widgetFrameWith(t, md, widgets.Options{
		Now: func() time.Time { return daemontest.Epoch.In(chicago) },
		Weather: func(string) (widgets.WeatherReport, error) {
			return widgets.WeatherReport{Data: &providers.Weather{
				Temperature: 39.3, High: 42.9, Low: 29.6, Conditions: "Clear sky", Icon: "clear-day",
				Units: providers.WeatherUnits{Temperature: "°F"}, Location: "Chicago",
				UpdatedAt: "2026-01-02T09:00:00-06:00",
			}}, nil
		},
	})
	if !sameFrame(fresh, want) {
		t.Fatal("the card should show the provider's Chicago morning (39°F, clear sky, H 43 L 30)")
	}

	// Upstream down and cache expired: the card still renders, marked stale.
	up.mu.Lock()
	up.fail = true
	up.mu.Unlock()
	h.Clock.Advance(time.Hour)
	stale := push(t, h, map[string]any{"template": md})
	if sameFrame(stale, fresh) || countBlack(stale) == 0 {
		t.Fatal("stale weather should still render, visibly different from fresh data")
	}
}

func TestWeatherWidgetWithoutDataDegradesLegibly(t *testing.T) {
	up := newWeatherUpstreams(t)
	up.fail = true
	h := daemontest.New(t, daemontest.WithProviderEndpoints(up.endpoints))
	mustSetProvider(t, h, "weather", map[string]any{
		"type":   "weather",
		"config": map[string]any{"location": "Chicago"},
	})

	resp, out := preview(t, h, "![](widget:weather?size=300x150)")

	if resp.StatusCode != http.StatusOK || len(out.ImagePNG) == 0 {
		t.Fatalf("preview: status %d, body %s; want the unavailable card", resp.StatusCode, resp.Body)
	}
}

func TestBadWidgetsAreRejectedWithAClearError(t *testing.T) {
	h := daemontest.New(t)
	for ref, want := range map[string]string{
		"widget:calender":              `unknown widget "calender"`,
		"widget:calendar?size=big":     `size "big"`,
		"widget:weather?provider=nope": `"nope"`,
	} {
		resp, out := preview(t, h, "![]("+ref+")")
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(out.Error, want) {
			t.Errorf("%s: status %d, body %s; want 400 mentioning %s", ref, resp.StatusCode, resp.Body, want)
		}
	}
}

func TestBaselineWidgetFailureKeepsTheLastGoodFrame(t *testing.T) {
	up := newWeatherUpstreams(t)
	h := daemontest.New(t, daemontest.WithProviderEndpoints(up.endpoints))
	mustSetProvider(t, h, "home", map[string]any{
		"type":   "weather",
		"config": map[string]any{"location": "Chicago"},
	})
	mustSaveBaseline(t, h, "dash", "![](widget:weather?provider=home&size=300x150)")
	mustActivate(t, h, "dash")
	good := h.Panel.Last()

	// The provider the widget names goes away: the next render fails.
	if resp := h.REST(t, http.MethodDelete, "/api/v1/providers/home", nil); resp.StatusCode/100 != 2 {
		t.Fatalf("delete provider: status %d, body %s", resp.StatusCode, resp.Body)
	}
	h.Clock.Advance(15 * time.Minute)

	if !showsMarkerOver(h.Panel.Last(), good) {
		t.Fatal("a failing widget should keep the last good frame with the error marker")
	}
	if st := getStatus(t, h); st.Baseline == nil || !strings.Contains(st.Baseline.Error, `"home"`) {
		t.Fatalf("baseline status = %+v, want the widget error", st.Baseline)
	}
}
