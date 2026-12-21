package daemon_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/justmiles/epd/lib/icons"
	"github.com/justmiles/epd/lib/panel"
	"github.com/justmiles/epd/lib/providers"
)

// The fixtures below describe the same Chicago morning (daemontest.Epoch,
// 09:04 local) in each backend's own format: clear now, 39.3°F, today
// 29.6-42.9°F, rain tomorrow, partly cloudy the day after.

const chicagoOffset = -6 * 3600

var (
	morning = time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC) // 09:00 local
	sunrise = time.Date(2026, 1, 2, 13, 18, 0, 0, time.UTC)
	sunset  = time.Date(2026, 1, 2, 22, 30, 0, 0, time.UTC)
)

const openMeteoForecast = `{"latitude":41.85,"longitude":-87.65,"timezone":"America/Chicago","utc_offset_seconds":-21600,
 "current":{"time":"2026-01-02T09:00","interval":900,"temperature_2m":39.3,"apparent_temperature":34.2,
   "relative_humidity_2m":72,"weather_code":0,"is_day":1,"wind_speed_10m":2.9,"wind_direction_10m":135},
 "daily":{"time":["2026-01-02","2026-01-03","2026-01-04"],"weather_code":[0,61,2],
   "temperature_2m_max":[42.9,40,38],"temperature_2m_min":[29.6,31,28],"precipitation_probability_max":[0,52,10],
   "sunrise":["2026-01-02T07:18","2026-01-03T07:18","2026-01-04T07:18"],
   "sunset":["2026-01-02T16:30","2026-01-03T16:31","2026-01-04T16:32"]}}`

const geocodeChicago = `{"results":[{"id":4887398,"name":"Chicago","latitude":41.85,"longitude":-87.65,"timezone":"America/Chicago","country_code":"US"}]}`

func owmCurrentJSON() string {
	return fmt.Sprintf(`{"coord":{"lon":-87.65,"lat":41.85},
 "weather":[{"id":800,"main":"Clear","description":"clear sky","icon":"01d"}],
 "main":{"temp":39.3,"feels_like":34.2,"temp_min":38.1,"temp_max":40.2,"pressure":1020,"humidity":72},
 "wind":{"speed":2.9,"deg":135},"clouds":{"all":0},"dt":%d,
 "sys":{"country":"US","sunrise":%d,"sunset":%d},"timezone":%d,"name":"Chicago","cod":200}`,
		morning.Unix(), sunrise.Unix(), sunset.Unix(), chicagoOffset)
}

// owmForecastJSON is 3-hourly entries from 12:00 local today for three days.
func owmForecastJSON() string {
	type entry struct {
		min, max, pop float64
		id            int
		desc, icon    string
	}
	special := map[time.Time]entry{
		time.Date(2026, 1, 2, 21, 0, 0, 0, time.UTC): {min: 41, max: 42.9, id: 800, desc: "clear sky", icon: "01d"},
		time.Date(2026, 1, 3, 3, 0, 0, 0, time.UTC):  {min: 29.6, max: 31, id: 800, desc: "clear sky", icon: "01n"},
		time.Date(2026, 1, 3, 18, 0, 0, 0, time.UTC): {min: 31, max: 40, pop: 0.52, id: 500, desc: "light rain", icon: "10d"},
		time.Date(2026, 1, 4, 18, 0, 0, 0, time.UTC): {min: 28, max: 38, pop: 0.1, id: 802, desc: "scattered clouds", icon: "03d"},
	}
	var list []string
	for t := time.Date(2026, 1, 2, 18, 0, 0, 0, time.UTC); t.Before(time.Date(2026, 1, 5, 6, 0, 0, 0, time.UTC)); t = t.Add(3 * time.Hour) {
		e, ok := special[t]
		if !ok {
			e = entry{min: 35, max: 35, id: 800, desc: "clear sky", icon: "01d"}
		}
		list = append(list, fmt.Sprintf(`{"dt":%d,"main":{"temp":%v,"temp_min":%v,"temp_max":%v},
  "weather":[{"id":%d,"main":"x","description":%q,"icon":%q}],"pop":%v}`, t.Unix(), e.max, e.min, e.max, e.id, e.desc, e.icon, e.pop))
	}
	return fmt.Sprintf(`{"cod":"200","cnt":%d,"list":[%s],"city":{"name":"Chicago","timezone":%d,"sunrise":%d,"sunset":%d}}`,
		len(list), strings.Join(list, ","), chicagoOffset, sunrise.Unix(), sunset.Unix())
}

// weatherUpstreams fakes Open-Meteo (forecast + geocoding) and
// OpenWeatherMap, recording each request's query.
type weatherUpstreams struct {
	endpoints providers.Endpoints
	mu        sync.Mutex
	queries   map[string][]url.Values // by path
	fail      bool
}

func newWeatherUpstreams(t *testing.T) *weatherUpstreams {
	t.Helper()
	w := &weatherUpstreams{queries: map[string][]url.Values{}}
	up := newUpstream(t, func(rw http.ResponseWriter, r *http.Request, _ int) {
		w.mu.Lock()
		w.queries[r.URL.Path] = append(w.queries[r.URL.Path], r.URL.Query())
		fail := w.fail
		w.mu.Unlock()
		if fail {
			http.Error(rw, `{"error":true,"reason":"down"}`, http.StatusServiceUnavailable)
			return
		}
		switch r.URL.Path {
		case "/v1/forecast":
			fmt.Fprint(rw, openMeteoForecast)
		case "/v1/search":
			fmt.Fprint(rw, geocodeChicago)
		case "/data/2.5/weather":
			if r.URL.Query().Get("appid") != "owm-key" {
				http.Error(rw, `{"cod":401,"message":"Invalid API key"}`, http.StatusUnauthorized)
				return
			}
			fmt.Fprint(rw, owmCurrentJSON())
		case "/data/2.5/forecast":
			fmt.Fprint(rw, owmForecastJSON())
		default:
			http.NotFound(rw, r)
		}
	})
	w.endpoints = providers.Endpoints{OpenMeteo: up.URL, Geocoding: up.URL, OpenWeatherMap: up.URL}
	return w
}

func (w *weatherUpstreams) query(path string) url.Values {
	w.mu.Lock()
	defer w.mu.Unlock()
	q := w.queries[path]
	if len(q) == 0 {
		return nil
	}
	return q[len(q)-1]
}

func TestWeatherBackendsProduceTheSameNormalizedData(t *testing.T) {
	up := newWeatherUpstreams(t)
	h := daemontest.New(t, daemontest.WithProviderEndpoints(up.endpoints))
	mustSetProvider(t, h, "om", map[string]any{
		"type":   "weather",
		"config": map[string]any{"location": "Chicago", "country": "US", "units": "imperial"},
	})
	mustSetProvider(t, h, "owm", map[string]any{
		"type":    "weather",
		"config":  map[string]any{"location": "Chicago", "country": "US", "units": "imperial", "backend": "openweathermap"},
		"secrets": map[string]any{"api_key": "owm-key"},
	})

	om, owm := getProviderData(t, h, "om"), getProviderData(t, h, "owm")

	if om.Error != "" || owm.Error != "" {
		t.Fatalf("errors: open-meteo %q, openweathermap %q", om.Error, owm.Error)
	}
	want := map[string]any{
		"temperature": 39.3, "feels_like": 34.2, "high": 42.9, "low": 29.6,
		"humidity": 72.0, "wind_speed": 2.9, "wind_direction": 135.0,
		"conditions": "Clear sky", "icon": "clear-day", "is_day": true,
		"units":   map[string]any{"temperature": "°F", "wind_speed": "mph"},
		"sunrise": "2026-01-02T07:18:00-06:00", "sunset": "2026-01-02T16:30:00-06:00",
		"location": "Chicago", "updated_at": "2026-01-02T09:00:00-06:00",
		"stale": false, "error": "",
	}
	for name, d := range map[string]map[string]any{"open-meteo": om.Data, "openweathermap": owm.Data} {
		for k, v := range want {
			if !reflect.DeepEqual(d[k], v) {
				t.Errorf("%s: %s = %#v, want %#v", name, k, d[k], v)
			}
		}
		if d["backend"] != name {
			t.Errorf("%s: backend = %v", name, d["backend"])
		}
		daily, _ := d["daily"].([]any)
		if len(daily) != 3 {
			t.Fatalf("%s: daily has %d days, want 3: %v", name, len(daily), d["daily"])
		}
		for i, wantDay := range []map[string]any{
			{"date": "2026-01-02", "high": 42.9, "low": 29.6, "icon": "clear-day", "precip_probability": 0.0},
			{"date": "2026-01-03", "high": 40.0, "low": 31.0, "icon": "rain", "precip_probability": 52.0},
			{"date": "2026-01-04", "high": 38.0, "low": 28.0, "icon": "partly-cloudy-day", "precip_probability": 10.0},
		} {
			day := daily[i].(map[string]any)
			for k, v := range wantDay {
				if !reflect.DeepEqual(day[k], v) {
					t.Errorf("%s: daily[%d].%s = %#v, want %#v", name, i, k, day[k], v)
				}
			}
			if c, _ := day["conditions"].(string); c == "" {
				t.Errorf("%s: daily[%d].conditions is empty", name, i)
			}
		}
	}
	if a, b := shape(om.Data), shape(owm.Data); a != b {
		t.Errorf("shapes differ:\nopen-meteo     %s\nopenweathermap %s", a, b)
	}

	q := up.query("/v1/forecast")
	if q.Get("latitude") != "41.85" || q.Get("longitude") != "-87.65" || q.Get("temperature_unit") != "fahrenheit" || q.Get("wind_speed_unit") != "mph" {
		t.Errorf("open-meteo query = %v", q)
	}
	if q := up.query("/data/2.5/weather"); q.Get("q") != "Chicago,US" || q.Get("units") != "imperial" {
		t.Errorf("openweathermap query = %v", q)
	}
}

// shape describes a JSON value's structure: keys and value kinds.
func shape(v any) string {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = k + ":" + shape(t[k])
		}
		return "{" + strings.Join(parts, ",") + "}"
	case []any:
		if len(t) == 0 {
			return "[]"
		}
		return "[" + shape(t[0]) + "]"
	default:
		return fmt.Sprintf("%T", v)
	}
}

func TestWeatherIconFeedsTheIconImageScheme(t *testing.T) {
	up := newWeatherUpstreams(t)
	h := daemontest.New(t, daemontest.WithProviderEndpoints(up.endpoints))
	mustSetProvider(t, h, "weather", map[string]any{"type": "weather", "config": map[string]any{"location": "41.85,-87.65"}})

	_, out := preview(t, h, "![](icon:{{ .weather.icon }}){width=64} {{ .weather.conditions }}")

	if len(out.Warnings) != 0 {
		t.Fatalf("warnings = %q", out.Warnings)
	}
	got := panel.FromImage(decodePNG(t, out.ImagePNG), 800, 480)
	if !sameFrame(got, literalFrame(t, "![](icon:clear-day){width=64} Clear sky")) {
		t.Fatal("template should render the weather icon by name")
	}
	if !slices.Contains(icons.Names(), "clear-day") {
		t.Fatal("icon vocabulary changed")
	}
	if q := up.query("/v1/search"); q != nil {
		t.Errorf("coordinates should not be geocoded, got %v", q)
	}
	if q := up.query("/v1/forecast"); q.Get("temperature_unit") != "celsius" || q.Get("wind_speed_unit") != "ms" {
		t.Errorf("metric should be the default, query = %v", q)
	}
}

func TestWeatherFailureKeepsTheLastDataWithInlineFlags(t *testing.T) {
	up := newWeatherUpstreams(t)
	h := daemontest.New(t, daemontest.WithProviderEndpoints(up.endpoints))
	mustSetProvider(t, h, "weather", map[string]any{
		"type": "weather", "config": map[string]any{"location": "41.85,-87.65", "cache_ttl": "10m"},
	})
	getProviderData(t, h, "weather")

	up.mu.Lock()
	up.fail = true
	up.mu.Unlock()
	h.Clock.Advance(10 * time.Minute)
	d := getProviderData(t, h, "weather")

	if !d.Stale || d.Data["stale"] != true || !strings.Contains(fmt.Sprint(d.Data["error"]), "503") || d.Data["temperature"] != 39.3 {
		t.Fatalf("data = %v, want cached weather with stale and the error inline", d.Data)
	}
}

func TestWeatherWithNoDataExposesTheError(t *testing.T) {
	h := daemontest.New(t) // weather endpoints unreachable
	mustSetProvider(t, h, "weather", map[string]any{"type": "weather", "config": map[string]any{"location": "41.85,-87.65"}})

	_, out := preview(t, h, "# {{ if .weather.error }}Weather unavailable{{ else }}{{ .weather.temperature }}{{ end }}")

	got := panel.FromImage(decodePNG(t, out.ImagePNG), 800, 480)
	if !sameFrame(got, literalFrame(t, "# Weather unavailable")) {
		t.Fatal("template should see .weather.error when there is no data")
	}
}

func TestOpenWeatherMapWithoutAnAPIKeyReportsTheMissingSecret(t *testing.T) {
	up := newWeatherUpstreams(t)
	h := daemontest.New(t, daemontest.WithProviderEndpoints(up.endpoints))
	mustSetProvider(t, h, "weather", map[string]any{
		"type": "weather", "config": map[string]any{"location": "60601", "country": "us", "backend": "openweathermap"},
	})

	d := getProviderData(t, h, "weather")

	if !strings.Contains(d.Error, "api_key") {
		t.Fatalf("error = %q, want it to name the api_key secret", d.Error)
	}
	mustSetProvider(t, h, "weather", map[string]any{
		"type": "weather", "config": map[string]any{"location": "60601", "country": "us", "backend": "openweathermap"},
		"secrets": map[string]any{"api_key": "owm-key"},
	})
	if d := getProviderData(t, h, "weather"); d.Error != "" {
		t.Fatalf("error after setting the key = %q", d.Error)
	}
	if q := up.query("/data/2.5/forecast"); q.Get("zip") != "60601,US" {
		t.Errorf("postal codes should use zip=, query = %v", q)
	}
	var list struct {
		Providers []struct {
			Secrets map[string]string `json:"secrets"`
		} `json:"providers"`
	}
	resp := h.REST(t, http.MethodGet, "/api/v1/providers", nil)
	if err := json.Unmarshal(resp.Body, &list); err != nil || len(list.Providers) != 1 || list.Providers[0].Secrets["api_key"] != "set" {
		t.Fatalf("list_providers = %s, want api_key shown as \"set\"", resp.Body)
	}
}
