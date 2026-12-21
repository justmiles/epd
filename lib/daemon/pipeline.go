package daemon

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/justmiles/epd/lib/render"
	"github.com/justmiles/epd/lib/tmpl"
)

// Template pipeline: provider data -> text/template (lib/tmpl) -> GFM
// (lib/render) -> 1-bit frame plus a report. Every template-driven screen
// (show_markdown, render_preview, baselines) renders through
// renderTemplate. It must be called without c.mu held: providers may do
// network I/O.
//
// Template data is a map keyed by data source (provider instance) name:
// {{ .time.now }}, {{ .weather.temperature }}. Built-in sources implement
// dataSource and live in c.sources; configured providers (http_json,
// weather) come from c.providers (lib/providers), which also adds
// {{ .providers.<name>.stale }} / .error / .fetched_at.

// dataSource supplies the value templates see under its name. An error
// fails the render (a baseline keeps its last good frame).
type dataSource interface {
	Data(now time.Time) (any, error)
}

// timeSource is the built-in "time" provider: {{ .time.now }} (a
// time.Time in the server timezone) and {{ .time.timezone }}.
type timeSource struct{ loc *time.Location }

func (s timeSource) Data(now time.Time) (any, error) {
	return map[string]any{"now": now.In(s.loc), "timezone": s.loc.String()}, nil
}

// templateError is a template that does not parse or execute. The message
// is text/template's, which includes the line number.
type templateError struct{ err error }

func (e *templateError) Error() string { return e.err.Error() }
func (e *templateError) Unwrap() error { return e.err }

// renderOutput is a rendered template.
type renderOutput struct {
	*render.Result
	Warnings []string
}

// missingValue is what text/template prints for a missing map key.
const missingValue = "<no value>"

// renderTemplate executes src with current provider data and renders the
// resulting Markdown at panel size. Overflow is reported in the result,
// not as an error; callers decide whether it is fatal.
func (c *core) renderTemplate(src string) (*renderOutput, error) {
	now := c.now()
	data, providerWarnings, err := c.templateData(now)
	if err != nil {
		return nil, err
	}
	md, err := tmpl.Execute(src, data, tmpl.Options{Now: func() time.Time { return now }})
	if err != nil {
		if len(providerWarnings) > 0 {
			// A template failing on missing data is usually a provider failing.
			err = fmt.Errorf("%w (%s)", err, strings.Join(providerWarnings, "; "))
		}
		return nil, &templateError{err}
	}
	w, h := c.panel.Width(), c.panel.Height()
	res, err := c.renderer.Markdown(md, w, h)
	if err != nil {
		return nil, contentError(err)
	}
	out := &renderOutput{Result: res, Warnings: providerWarnings}
	if strings.Contains(md, missingValue) {
		out.Warnings = append(out.Warnings, fmt.Sprintf(
			"the template referenced a missing value, shown as %q; check provider names and field names", missingValue))
	}
	if res.OverflowPx > 0 {
		out.Warnings = append(out.Warnings, (&overflowError{OverflowPx: res.OverflowPx, Width: w, Height: h}).Error())
	}
	return out, nil
}

// now is the current time in the server timezone.
func (c *core) now() time.Time {
	c.mu.Lock()
	loc := c.loc
	c.mu.Unlock()
	return c.clock.Now().In(loc)
}

// templateData collects every source's data, keyed by source name:
// built-in sources (c.sources) plus configured providers (c.providers).
// Provider fetch failures are not errors: the registry serves cached data
// with stale/error flags and they come back as warnings.
func (c *core) templateData(now time.Time) (map[string]any, []string, error) {
	data, err := c.builtinData(now)
	if err != nil {
		return nil, nil, err
	}
	var warnings []string
	if c.providers != nil {
		pd, w := c.providers.TemplateData(now)
		for k, v := range pd {
			data[k] = v
		}
		warnings = w
	}
	return data, warnings, nil
}

// builtinData collects the built-in sources' data.
func (c *core) builtinData(now time.Time) (map[string]any, error) {
	c.mu.Lock()
	names := make([]string, 0, len(c.sources))
	sources := make(map[string]dataSource, len(c.sources))
	for n, s := range c.sources {
		names = append(names, n)
		sources[n] = s
	}
	c.mu.Unlock()
	sort.Strings(names)

	data := make(map[string]any, len(names))
	var errs []error
	for _, n := range names {
		v, err := sources[n].Data(now)
		if err != nil {
			errs = append(errs, fmt.Errorf("provider %q: %w", n, err))
			continue
		}
		data[n] = v
	}
	return data, errors.Join(errs...)
}
