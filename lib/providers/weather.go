package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// weather: current conditions and a short daily forecast, normalized to
// the same fields whatever the backend.
//
//	{"location": "Chicago" | "60601" | "41.88,-87.63", "country": "US",
//	 "units": "metric" | "imperial", "language": "en",
//	 "backend": "open-meteo" | "openweathermap", "days": 3, "cache_ttl": "10m"}
//
// open-meteo (default) needs no key; openweathermap needs the instance
// secret "api_key". language only affects OpenWeatherMap's conditions
// text (Open-Meteo conditions are English).

func init() { RegisterType("weather", newWeather) }

const (
	defaultWeatherTTL = 10 * time.Minute
	backendOpenMeteo  = "open-meteo"
	backendOWM        = "openweathermap"
	// APIKeySecret is the secret holding the OpenWeatherMap API key.
	APIKeySecret = "api_key"
)

// Weather is the normalized weather data. Templates see it as a map with
// these JSON field names: {{ .weather.temperature }}, {{ .weather.icon }}.
type Weather struct {
	Temperature   float64      `json:"temperature"`
	FeelsLike     float64      `json:"feels_like"`
	High          float64      `json:"high"`
	Low           float64      `json:"low"`
	Humidity      float64      `json:"humidity"`
	WindSpeed     float64      `json:"wind_speed"`
	WindDirection float64      `json:"wind_direction"`
	Conditions    string       `json:"conditions"`
	Icon          string       `json:"icon"` // an icon: name (lib/icons)
	IsDay         bool         `json:"is_day"`
	Code          int          `json:"code"` // backend-specific (WMO or OWM id)
	Backend       string       `json:"backend"`
	Units         WeatherUnits `json:"units"`
	Sunrise       string       `json:"sunrise"` // RFC 3339, location's offset
	Sunset        string       `json:"sunset"`
	Location      string       `json:"location"`
	UpdatedAt     string       `json:"updated_at"`
	Daily         []WeatherDay `json:"daily"`
	// Stale and Error are filled by the registry's cache.
	Stale bool   `json:"stale"`
	Error string `json:"error"`
}

// WeatherUnits names the units of the numeric fields.
type WeatherUnits struct {
	Temperature string `json:"temperature"`
	WindSpeed   string `json:"wind_speed"`
}

// WeatherDay is one day of the forecast (index 0 is today).
type WeatherDay struct {
	Date              string  `json:"date"` // YYYY-MM-DD, location's calendar
	High              float64 `json:"high"`
	Low               float64 `json:"low"`
	Icon              string  `json:"icon"`
	Conditions        string  `json:"conditions"`
	PrecipProbability float64 `json:"precip_probability"` // percent
}

// unitSystem is the weather config's units: metric or imperial.
type unitSystem string

const (
	unitsMetric   unitSystem = "metric"
	unitsImperial unitSystem = "imperial"
)

// labels names the units of the numeric weather fields.
func (u unitSystem) labels() WeatherUnits {
	if u == unitsImperial {
		return WeatherUnits{Temperature: "°F", WindSpeed: "mph"}
	}
	return WeatherUnits{Temperature: "°C", WindSpeed: "m/s"}
}

// weatherFetch fetches from one backend. The result is completed
// (backend, units, daily) by weatherProvider.Fetch.
type weatherFetch func(p *weatherProvider, ctx context.Context, env Env) (*Weather, error)

// weatherBackends is the single place backends are dispatched; newWeather
// rejects any backend not listed here.
var weatherBackends = map[string]weatherFetch{
	backendOpenMeteo: (*weatherProvider).fetchOpenMeteo,
	backendOWM:       (*weatherProvider).fetchOWM,
}

type weatherConfig struct {
	Location string     `json:"location"`
	Country  string     `json:"country"`
	Units    unitSystem `json:"units"`
	Language string     `json:"language"`
	Backend  string     `json:"backend"`
	Days     int        `json:"days"`
	CacheTTL duration   `json:"cache_ttl"`
}

type weatherProvider struct {
	cfg   weatherConfig
	ttl   time.Duration
	fetch weatherFetch // weatherBackends[cfg.Backend]

	mu  sync.Mutex
	geo *place // Open-Meteo geocoding result, resolved once
}

// place is a resolved location.
type place struct {
	Name     string
	Lat, Lon float64
}

func newWeather(raw json.RawMessage) (Provider, error) {
	var cfg weatherConfig
	if err := strictDecode(raw, &cfg); err != nil {
		return nil, err
	}
	cfg.Location = strings.TrimSpace(cfg.Location)
	if cfg.Location == "" {
		return nil, errors.New(`location is required (a place name, a ZIP/postal code, or "lat,lon")`)
	}
	switch cfg.Units {
	case "":
		cfg.Units = unitsMetric
	case unitsMetric, unitsImperial:
	default:
		return nil, fmt.Errorf("units %q: want %s or %s", cfg.Units, unitsMetric, unitsImperial)
	}
	if cfg.Backend == "" {
		cfg.Backend = backendOpenMeteo
	}
	fetch, ok := weatherBackends[cfg.Backend]
	if !ok {
		return nil, fmt.Errorf("backend %q: want %s or %s", cfg.Backend, backendOpenMeteo, backendOWM)
	}
	if cfg.Language == "" {
		cfg.Language = "en"
	}
	switch {
	case cfg.Days == 0:
		cfg.Days = 3
	case cfg.Days < 1 || cfg.Days > 5:
		return nil, fmt.Errorf("days %d: want 1-5", cfg.Days)
	}
	ttl, err := cfg.CacheTTL.orDefault(defaultWeatherTTL)
	if err != nil {
		return nil, err
	}
	return &weatherProvider{cfg: cfg, ttl: ttl, fetch: fetch}, nil
}

func (p *weatherProvider) TTL() time.Duration { return p.ttl }

// InlineFlags: weather data carries stale/error itself.
func (p *weatherProvider) InlineFlags() bool { return true }

func (p *weatherProvider) Fetch(ctx context.Context, env Env) (any, error) {
	w, err := p.fetch(p, ctx, env)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.cfg.Backend, err)
	}
	w.Backend = p.cfg.Backend
	w.Units = p.cfg.Units.labels()
	if w.Daily == nil {
		w.Daily = []WeatherDay{}
	}
	return toMap(w)
}

// coords parses "lat,lon".
func coords(s string) (lat, lon float64, ok bool) {
	a, b, found := strings.Cut(s, ",")
	if !found {
		return 0, 0, false
	}
	lat, err1 := strconv.ParseFloat(strings.TrimSpace(a), 64)
	lon, err2 := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if err1 != nil || err2 != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return 0, 0, false
	}
	return lat, lon, true
}

// toMap converts v to the JSON-shaped map templates see.
func toMap(v any) (map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	return m, json.Unmarshal(b, &m)
}

// rfc3339 formats t, or "" for the zero time.
func rfc3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

// capitalize upper-cases the first letter.
func capitalize(s string) string {
	for i, r := range s {
		return strings.ToUpper(string(r)) + s[i+len(string(r)):]
	}
	return s
}
