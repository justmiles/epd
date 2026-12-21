package providers

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// OpenWeatherMap backend (free tier): current weather from
// /data/2.5/weather, daily high/low from the 5-day/3-hour forecast
// (/data/2.5/forecast) grouped by local date. The current endpoint's
// temp_min/temp_max is the spread across the city, not the daily range.

type owmCondition struct {
	ID          int    `json:"id"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
}

type owmCurrent struct {
	Weather []owmCondition `json:"weather"`
	Main    struct {
		Temp      float64 `json:"temp"`
		FeelsLike float64 `json:"feels_like"`
		TempMin   float64 `json:"temp_min"`
		TempMax   float64 `json:"temp_max"`
		Humidity  float64 `json:"humidity"`
	} `json:"main"`
	Wind struct {
		Speed float64 `json:"speed"`
		Deg   float64 `json:"deg"`
	} `json:"wind"`
	Sys struct {
		Sunrise int64 `json:"sunrise"`
		Sunset  int64 `json:"sunset"`
	} `json:"sys"`
	Dt       int64  `json:"dt"`
	Timezone int    `json:"timezone"`
	Name     string `json:"name"`
}

type owmForecast struct {
	List []struct {
		Dt   int64 `json:"dt"`
		Main struct {
			TempMin float64 `json:"temp_min"`
			TempMax float64 `json:"temp_max"`
		} `json:"main"`
		Weather []owmCondition `json:"weather"`
		Pop     float64        `json:"pop"`
	} `json:"list"`
	City struct {
		Timezone int `json:"timezone"`
	} `json:"city"`
}

func (p *weatherProvider) owmQuery(key string) url.Values {
	q := url.Values{"appid": {key}, "units": {string(p.cfg.Units)}, "lang": {p.cfg.Language}}
	loc := p.cfg.Location
	country := strings.ToUpper(p.cfg.Country)
	switch lat, lon, ok := coords(loc); {
	case ok:
		q.Set("lat", strconv.FormatFloat(lat, 'f', -1, 64))
		q.Set("lon", strconv.FormatFloat(lon, 'f', -1, 64))
	case isPostalCode(loc):
		if country != "" {
			loc += "," + country
		}
		q.Set("zip", loc)
	default:
		if country != "" {
			loc += "," + country
		}
		q.Set("q", loc)
	}
	return q
}

// isPostalCode reports whether s looks like a postal code (digits, maybe
// with a space or dash) rather than a place name.
func isPostalCode(s string) bool {
	digits := 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == ' ' || r == '-':
		default:
			return false
		}
	}
	return digits >= 3
}

func (p *weatherProvider) fetchOWM(ctx context.Context, env Env) (*Weather, error) {
	key, ok := env.Secret(APIKeySecret)
	if !ok {
		return nil, errors.New("secret \"api_key\" is not set; set it with set_provider's secrets")
	}
	q := p.owmQuery(key).Encode()
	var cur owmCurrent
	if err := p.owmGet(ctx, env, "/data/2.5/weather?"+q, &cur); err != nil {
		return nil, err
	}
	var fc owmForecast
	if err := p.owmGet(ctx, env, "/data/2.5/forecast?"+q, &fc); err != nil {
		return nil, err
	}

	loc := time.FixedZone("", cur.Timezone)
	cond := owmCondition{ID: 0, Description: ""}
	if len(cur.Weather) > 0 {
		cond = cur.Weather[0]
	}
	isDay := !strings.HasSuffix(cond.Icon, "n")
	w := &Weather{
		Temperature: cur.Main.Temp, FeelsLike: cur.Main.FeelsLike, Humidity: cur.Main.Humidity,
		WindSpeed: cur.Wind.Speed, WindDirection: cur.Wind.Deg,
		Code: cond.ID, IsDay: isDay,
		Conditions: capitalize(cond.Description), Icon: owmIcon(cond.ID, isDay),
		Location:  cur.Name,
		UpdatedAt: rfc3339(unixIn(cur.Dt, loc)),
		Sunrise:   rfc3339(unixIn(cur.Sys.Sunrise, loc)),
		Sunset:    rfc3339(unixIn(cur.Sys.Sunset, loc)),
	}

	// Daily: group forecast entries by local date; today also counts the
	// current reading (the forecast starts at the next 3-hour slot).
	fcLoc := time.FixedZone("", fc.City.Timezone)
	today := unixIn(cur.Dt, loc).Format(time.DateOnly)
	if cur.Dt == 0 {
		today = env.Now.In(loc).Format(time.DateOnly)
	}
	type acc struct {
		day      WeatherDay
		noonDist time.Duration
	}
	days := map[string]*acc{today: {
		day:      WeatherDay{Date: today, High: cur.Main.Temp, Low: cur.Main.Temp, Icon: owmIcon(cond.ID, true), Conditions: capitalize(cond.Description)},
		noonDist: noonDistance(unixIn(cur.Dt, loc)),
	}}
	order := []string{today}
	for _, e := range fc.List {
		t := unixIn(e.Dt, fcLoc)
		date := t.Format(time.DateOnly)
		if date < today {
			continue
		}
		a, ok := days[date]
		if !ok {
			a = &acc{day: WeatherDay{Date: date, High: e.Main.TempMax, Low: e.Main.TempMin}, noonDist: math.MaxInt64}
			days[date] = a
			order = append(order, date)
		}
		a.day.High = math.Max(a.day.High, e.Main.TempMax)
		a.day.Low = math.Min(a.day.Low, e.Main.TempMin)
		a.day.PrecipProbability = math.Max(a.day.PrecipProbability, math.Round(e.Pop*100))
		if d := noonDistance(t); d < a.noonDist && len(e.Weather) > 0 {
			a.noonDist = d
			a.day.Icon, a.day.Conditions = owmIcon(e.Weather[0].ID, true), capitalize(e.Weather[0].Description)
		}
	}
	for _, date := range order {
		if len(w.Daily) == p.cfg.Days {
			break
		}
		w.Daily = append(w.Daily, days[date].day)
	}
	w.High, w.Low = w.Daily[0].High, w.Daily[0].Low
	return w, nil
}

func (p *weatherProvider) owmGet(ctx context.Context, env Env, pathQuery string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, env.Endpoints.OpenWeatherMap+pathQuery, nil)
	if err != nil {
		return err
	}
	if err := getJSON(env.HTTP, req, v); err != nil {
		return fmt.Errorf("%s: %w", strings.SplitN(pathQuery, "?", 2)[0], err)
	}
	return nil
}

func unixIn(sec int64, loc *time.Location) time.Time {
	if sec == 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0).In(loc)
}

// noonDistance is how far t is from local noon on its day.
func noonDistance(t time.Time) time.Duration {
	noon := time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, t.Location())
	d := t.Sub(noon)
	if d < 0 {
		d = -d
	}
	return d
}
