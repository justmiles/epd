package daemon

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
	_ "time/tzdata" // timezones work without the system zoneinfo database
)

// Settings: server tunables agents can read and change (get_settings,
// set_settings). Options (seeded from environment variables by `epd
// serve`) give the initial values; a value changed through the API is
// persisted in settings.json and wins over Options from then on. Fields
// never changed through the API keep following Options.
//
// The live values sit where they are used: c.loc (timezone for templates
// and the scheduler), c.renderInterval (re-render tick) and
// c.writer.minInterval (panel write coalescing).

const settingsFile = "settings.json"

// MinRenderInterval is the shortest re-render interval set_settings accepts.
const MinRenderInterval = time.Minute

// duration is a time.Duration that is a Go duration string in JSON
// ("15m0s") and also accepts a number of seconds.
type duration time.Duration

func (d duration) MarshalJSON() ([]byte, error) { return json.Marshal(time.Duration(d).String()) }

func (d *duration) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	p, err := parseDuration("duration", v)
	if err != nil {
		return err
	}
	*d = duration(p)
	return nil
}

// parseDuration accepts seconds (number) or a Go duration string.
func parseDuration(name string, v any) (time.Duration, error) {
	switch t := v.(type) {
	case string:
		d, err := time.ParseDuration(strings.TrimSpace(t))
		if err != nil {
			return 0, &argError{fmt.Sprintf("%s %q: want seconds or a duration like \"30s\", \"15m\"", name, t)}
		}
		return d, nil
	case float64:
		if math.Abs(t) > math.MaxInt64/float64(time.Second) {
			return 0, &argError{name + " is too large"}
		}
		return time.Duration(t * float64(time.Second)), nil
	default:
		return 0, &argError{fmt.Sprintf("%s: want seconds or a duration string, got %T", name, v)}
	}
}

// settingsRecord is settings.json: only the values set through the API.
type settingsRecord struct {
	Timezone       string         `json:"timezone,omitempty"`
	RenderInterval *duration      `json:"render_interval,omitempty"`
	MinInterval    *duration      `json:"min_interval,omitempty"`
	DefaultTTL     *duration      `json:"default_ttl,omitempty"`
	Refresh        *refreshRecord `json:"refresh,omitempty"`
}

// refreshRecord is the refresh tuning set through the API.
type refreshRecord struct {
	PartialMaxArea *float64  `json:"partial_max_area,omitempty"`
	FullEvery      *int      `json:"full_every,omitempty"`
	FullMaxAge     *duration `json:"full_max_age,omitempty"`
}

// settingsView is the get_settings / set_settings result.
type settingsView struct {
	Timezone       string      `json:"timezone"`
	RenderInterval duration    `json:"render_interval"`
	MinInterval    duration    `json:"min_interval"`
	DefaultTTL     duration    `json:"default_ttl"` // 0s: pushes without a ttl stay
	Refresh        refreshView `json:"refresh"`
}

// refreshView is RefreshTuning in the API.
type refreshView struct {
	PartialMaxArea float64  `json:"partial_max_area"`
	FullEvery      int      `json:"full_every"`
	FullMaxAge     duration `json:"full_max_age"`
}

// settingsInput is the set_settings argument set; omitted fields are
// unchanged. Durations are seconds or Go duration strings.
type settingsInput struct {
	Timezone       *string       `json:"timezone"`
	RenderInterval any           `json:"render_interval"`
	MinInterval    any           `json:"min_interval"`
	DefaultTTL     any           `json:"default_ttl"`
	Refresh        *refreshInput `json:"refresh"`
}

// refreshInput is the refresh part of set_settings.
type refreshInput struct {
	PartialMaxArea *float64 `json:"partial_max_area"`
	FullEvery      *int     `json:"full_every"`
	FullMaxAge     any      `json:"full_max_age"`
}

// settingsChange is a validated settingsInput.
type settingsChange struct {
	loc            *time.Location
	renderInterval *time.Duration
	minInterval    *time.Duration
	defaultTTL     *time.Duration
	partialMaxArea *float64
	fullEvery      *int
	fullMaxAge     *time.Duration
}

// MinFullMaxAge is the shortest forced-full-refresh age set_settings accepts.
const MinFullMaxAge = time.Minute

func parseRefreshTuning(in *refreshInput, ch *settingsChange) error {
	if in == nil {
		return nil
	}
	if a := in.PartialMaxArea; a != nil {
		if *a <= 0 || *a > 1 {
			return &argError{"refresh.partial_max_area must be a fraction of the panel in (0, 1]"}
		}
		ch.partialMaxArea = a
	}
	if n := in.FullEvery; n != nil {
		if *n < 1 {
			return &argError{"refresh.full_every must be at least 1"}
		}
		ch.fullEvery = n
	}
	if in.FullMaxAge != nil {
		d, err := parseDuration("refresh.full_max_age", in.FullMaxAge)
		if err != nil {
			return err
		}
		if d < MinFullMaxAge {
			return &argError{fmt.Sprintf("refresh.full_max_age must be at least %s", MinFullMaxAge)}
		}
		ch.fullMaxAge = &d
	}
	return nil
}

func parseSettings(in settingsInput) (settingsChange, error) {
	var ch settingsChange
	if in.Timezone != nil {
		name := strings.TrimSpace(*in.Timezone)
		loc, err := time.LoadLocation(name)
		if name == "" || name == "Local" || err != nil {
			return ch, &argError{fmt.Sprintf("timezone %q: use an IANA name like \"America/Chicago\" or \"UTC\"", *in.Timezone)}
		}
		ch.loc = loc
	}
	if in.RenderInterval != nil {
		d, err := parseDuration("render_interval", in.RenderInterval)
		if err != nil {
			return ch, err
		}
		if d < MinRenderInterval {
			return ch, &argError{fmt.Sprintf("render_interval must be at least %s", MinRenderInterval)}
		}
		ch.renderInterval = &d
	}
	if in.MinInterval != nil {
		d, err := parseDuration("min_interval", in.MinInterval)
		if err != nil {
			return ch, err
		}
		if d < 0 {
			return ch, &argError{"min_interval must not be negative"}
		}
		ch.minInterval = &d
	}
	if in.DefaultTTL != nil {
		d, set, err := parseTTL(in.DefaultTTL)
		if err != nil {
			return ch, &argError{strings.Replace(err.Error(), "ttl", "default_ttl", 1)}
		}
		if set {
			ch.defaultTTL = &d
		}
	}
	return ch, parseRefreshTuning(in.Refresh, &ch)
}

// applySettingsLocked makes ch live and reports whether the timezone
// changed. Caller holds c.mu.
func (c *core) applySettingsLocked(ch settingsChange) (tzChanged bool) {
	if ch.loc != nil && ch.loc.String() != c.loc.String() {
		c.loc = ch.loc
		c.sources["time"] = timeSource{ch.loc}
		c.schedGen++
		tzChanged = true
	}
	if ch.renderInterval != nil && *ch.renderInterval != c.renderInterval {
		c.renderInterval = *ch.renderInterval
		if c.tick != nil {
			c.tick.Stop()
			c.armTickLocked()
		}
	}
	if ch.minInterval != nil {
		c.writer.minInterval = *ch.minInterval
	}
	if ch.defaultTTL != nil {
		c.defaultTTL = *ch.defaultTTL
	}
	if ch.partialMaxArea != nil {
		c.writer.tuning.PartialMaxArea = *ch.partialMaxArea
	}
	if ch.fullEvery != nil {
		c.writer.tuning.FullEvery = *ch.fullEvery
	}
	if ch.fullMaxAge != nil {
		c.writer.tuning.FullMaxAge = *ch.fullMaxAge
	}
	return tzChanged
}

// merge records ch in the persisted record.
func (r *settingsRecord) merge(ch settingsChange) {
	if ch.loc != nil {
		r.Timezone = ch.loc.String()
	}
	if ch.renderInterval != nil {
		d := duration(*ch.renderInterval)
		r.RenderInterval = &d
	}
	if ch.minInterval != nil {
		d := duration(*ch.minInterval)
		r.MinInterval = &d
	}
	if ch.defaultTTL != nil {
		d := duration(*ch.defaultTTL)
		r.DefaultTTL = &d
	}
	if ch.partialMaxArea == nil && ch.fullEvery == nil && ch.fullMaxAge == nil {
		return
	}
	rr := refreshRecord{}
	if r.Refresh != nil {
		rr = *r.Refresh
	}
	if ch.partialMaxArea != nil {
		rr.PartialMaxArea = ch.partialMaxArea
	}
	if ch.fullEvery != nil {
		rr.FullEvery = ch.fullEvery
	}
	if ch.fullMaxAge != nil {
		d := duration(*ch.fullMaxAge)
		rr.FullMaxAge = &d
	}
	r.Refresh = &rr
}

// restoreSettingsLocked applies settings.json over the Options values.
// Caller holds c.mu.
func (c *core) restoreSettingsLocked() {
	if _, err := c.store.readJSON(settingsFile, &c.settings); err != nil {
		logf("restore settings: %v", err)
		c.settings = settingsRecord{}
		return
	}
	var ch settingsChange
	if tz := c.settings.Timezone; tz != "" {
		loc, err := time.LoadLocation(tz)
		if err != nil {
			logf("restore settings: timezone %q: %v", tz, err)
		} else {
			ch.loc = loc
		}
	}
	if d := c.settings.RenderInterval; d != nil && *d > 0 {
		v := time.Duration(*d)
		ch.renderInterval = &v
	}
	if d := c.settings.MinInterval; d != nil && *d >= 0 {
		v := time.Duration(*d)
		ch.minInterval = &v
	}
	if d := c.settings.DefaultTTL; d != nil && *d >= 0 {
		v := time.Duration(*d)
		ch.defaultTTL = &v
	}
	if r := c.settings.Refresh; r != nil {
		// Restore only values parseRefreshTuning would accept.
		if a := r.PartialMaxArea; a != nil && *a > 0 && *a <= 1 {
			ch.partialMaxArea = a
		}
		if n := r.FullEvery; n != nil && *n >= 1 {
			ch.fullEvery = n
		}
		if d := r.FullMaxAge; d != nil && time.Duration(*d) >= MinFullMaxAge {
			v := time.Duration(*d)
			ch.fullMaxAge = &v
		}
	}
	c.applySettingsLocked(ch)
}

func (c *core) settingsViewLocked() settingsView {
	t := c.writer.tuning
	return settingsView{
		Timezone:       c.loc.String(),
		RenderInterval: duration(c.renderInterval),
		MinInterval:    duration(c.writer.minInterval),
		DefaultTTL:     duration(c.defaultTTL),
		Refresh:        refreshView{PartialMaxArea: t.PartialMaxArea, FullEvery: t.FullEvery, FullMaxAge: duration(t.FullMaxAge)},
	}
}

// --- operations ---

func (c *core) getSettings() settingsView {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.settingsViewLocked()
}

// setSettings validates and applies a partial update, persists it, and
// when the timezone changed re-evaluates the schedule and re-renders the
// active baseline so shown times follow.
func (c *core) setSettings(in settingsInput) (settingsView, error) {
	ch, err := parseSettings(in)
	if err != nil {
		return settingsView{}, err
	}
	c.mu.Lock()
	rec := c.settings
	rec.merge(ch)
	if err := c.store.writeJSON(settingsFile, rec); err != nil {
		c.mu.Unlock()
		return settingsView{}, fmt.Errorf("persist settings: %w", err)
	}
	c.settings = rec
	tzChanged := c.applySettingsLocked(ch)
	c.mu.Unlock()

	if tzChanged {
		c.applySchedule()
		c.mu.Lock()
		name, gen := c.baselines.Active, c.baselineGen
		src := c.baselines.Baselines[name].Template
		c.mu.Unlock()
		if name != "" {
			c.rerender(gen, src)
		}
	}
	return c.getSettings(), nil
}
