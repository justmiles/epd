package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Open-Meteo backend: https://open-meteo.com/en/docs (no key). Place names
// and postal codes are resolved once through the geocoding API.

type omForecast struct {
	UTCOffsetSeconds int `json:"utc_offset_seconds"`
	Current          struct {
		Time                string  `json:"time"`
		Temperature         float64 `json:"temperature_2m"`
		ApparentTemperature float64 `json:"apparent_temperature"`
		RelativeHumidity    float64 `json:"relative_humidity_2m"`
		WeatherCode         int     `json:"weather_code"`
		IsDay               int     `json:"is_day"`
		WindSpeed           float64 `json:"wind_speed_10m"`
		WindDirection       float64 `json:"wind_direction_10m"`
	} `json:"current"`
	Daily struct {
		Time        []string   `json:"time"`
		WeatherCode []int      `json:"weather_code"`
		Max         []float64  `json:"temperature_2m_max"`
		Min         []float64  `json:"temperature_2m_min"`
		PrecipProb  []*float64 `json:"precipitation_probability_max"`
		Sunrise     []string   `json:"sunrise"`
		Sunset      []string   `json:"sunset"`
	} `json:"daily"`
}

type omGeocode struct {
	Results []struct {
		Name      string  `json:"name"`
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
	} `json:"results"`
}

func (p *weatherProvider) place(ctx context.Context, env Env) (*place, error) {
	if lat, lon, ok := coords(p.cfg.Location); ok {
		return &place{Name: p.cfg.Location, Lat: lat, Lon: lon}, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.geo != nil {
		return p.geo, nil
	}
	q := url.Values{"name": {p.cfg.Location}, "count": {"1"}, "language": {p.cfg.Language}, "format": {"json"}}
	if p.cfg.Country != "" {
		q.Set("countryCode", strings.ToUpper(p.cfg.Country))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, env.Endpoints.Geocoding+"/v1/search?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	var g omGeocode
	if err := getJSON(env.HTTP, req, &g); err != nil {
		return nil, fmt.Errorf("geocoding %q: %w", p.cfg.Location, err)
	}
	if len(g.Results) == 0 {
		return nil, fmt.Errorf("location %q not found; try \"City\", a postal code with country, or \"lat,lon\"", p.cfg.Location)
	}
	r := g.Results[0]
	p.geo = &place{Name: r.Name, Lat: r.Latitude, Lon: r.Longitude}
	return p.geo, nil
}

func (p *weatherProvider) fetchOpenMeteo(ctx context.Context, env Env) (*Weather, error) {
	pl, err := p.place(ctx, env)
	if err != nil {
		return nil, err
	}
	q := url.Values{
		"latitude":      {strconv.FormatFloat(pl.Lat, 'f', -1, 64)},
		"longitude":     {strconv.FormatFloat(pl.Lon, 'f', -1, 64)},
		"current":       {"temperature_2m,apparent_temperature,relative_humidity_2m,weather_code,is_day,wind_speed_10m,wind_direction_10m"},
		"daily":         {"weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max,sunrise,sunset"},
		"timezone":      {"auto"},
		"forecast_days": {strconv.Itoa(p.cfg.Days)},
	}
	if p.cfg.Units == unitsImperial {
		q.Set("temperature_unit", "fahrenheit")
		q.Set("wind_speed_unit", "mph")
	} else {
		q.Set("temperature_unit", "celsius")
		q.Set("wind_speed_unit", "ms")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, env.Endpoints.OpenMeteo+"/v1/forecast?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	var f omForecast
	if err := getJSON(env.HTTP, req, &f); err != nil {
		return nil, err
	}

	loc := time.FixedZone("", f.UTCOffsetSeconds)
	local := func(s string) time.Time {
		t, err := time.ParseInLocation("2006-01-02T15:04", s, loc)
		if err != nil {
			return time.Time{}
		}
		return t
	}
	cur := f.Current
	isDay := cur.IsDay == 1
	w := &Weather{
		Temperature: cur.Temperature, FeelsLike: cur.ApparentTemperature, Humidity: cur.RelativeHumidity,
		WindSpeed: cur.WindSpeed, WindDirection: cur.WindDirection,
		Code: cur.WeatherCode, IsDay: isDay,
		Conditions: wmoConditions(cur.WeatherCode), Icon: wmoIcon(cur.WeatherCode, isDay),
		Location: pl.Name, UpdatedAt: rfc3339(local(cur.Time)),
	}
	d := f.Daily
	for i, date := range d.Time {
		day := WeatherDay{Date: date}
		if i < len(d.Max) {
			day.High = d.Max[i]
		}
		if i < len(d.Min) {
			day.Low = d.Min[i]
		}
		if i < len(d.WeatherCode) {
			day.Icon, day.Conditions = wmoIcon(d.WeatherCode[i], true), wmoConditions(d.WeatherCode[i])
		} else {
			day.Icon = fallbackIcon
		}
		if i < len(d.PrecipProb) && d.PrecipProb[i] != nil {
			day.PrecipProbability = *d.PrecipProb[i]
		}
		w.Daily = append(w.Daily, day)
	}
	if len(w.Daily) > 0 {
		w.High, w.Low = w.Daily[0].High, w.Daily[0].Low
	} else {
		w.High, w.Low = w.Temperature, w.Temperature
	}
	if len(d.Sunrise) > 0 {
		w.Sunrise = rfc3339(local(d.Sunrise[0]))
	}
	if len(d.Sunset) > 0 {
		w.Sunset = rfc3339(local(d.Sunset[0]))
	}
	return w, nil
}
