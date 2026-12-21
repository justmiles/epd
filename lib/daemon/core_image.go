package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/justmiles/epd/lib/providers"
	"github.com/justmiles/epd/lib/render"
	"github.com/justmiles/epd/lib/widgets"
)

// newRenderer builds the renderer shared by every screen. Extra Markdown
// image schemes are registered here with render.WithScheme: widget: draws
// with the server clock and timezone (c.now) and reads weather providers
// from c.providers. Rendering runs without c.mu held, so both are safe to
// call from the scheme.
func newRenderer(opts Options, c *core) *render.Renderer {
	ro := []render.Option{render.WithScheme("widget", widgets.Scheme(widgets.Options{
		Now:     c.now,
		Weather: c.weatherReport,
	}))}
	if opts.HTTPClient != nil {
		ro = append(ro, render.WithHTTPClient(opts.HTTPClient))
	}
	return render.New(ro...)
}

// weatherReport adapts a weather provider instance's snapshot for the
// weather widget.
func (c *core) weatherReport(name string) (widgets.WeatherReport, error) {
	if c.providers == nil {
		return widgets.WeatherReport{}, &providers.NotFoundError{Name: name}
	}
	snap, err := c.providers.Get(c.clock.Now(), name)
	if err != nil {
		return widgets.WeatherReport{}, err
	}
	if snap.Type != "weather" {
		return widgets.WeatherReport{}, fmt.Errorf("provider %q is a %s provider, not weather", name, snap.Type)
	}
	rep := widgets.WeatherReport{Stale: snap.Stale, Error: snap.Error}
	if snap.HasData && snap.Data != nil {
		raw, err := json.Marshal(snap.Data)
		if err != nil {
			return rep, err
		}
		var w providers.Weather
		if err := json.Unmarshal(raw, &w); err != nil {
			return rep, fmt.Errorf("provider %q: %w", name, err)
		}
		rep.Data = &w
	}
	return rep, nil
}

// showImageInput is the show_image argument set. Exactly one of PNG and URL
// is required; Dither defaults to true.
type showImageInput struct {
	PNG    []byte `json:"png"`
	URL    string `json:"url"`
	Dither *bool  `json:"dither"`
	Title  string `json:"title"`
	Source string `json:"source"`
	// TTL is seconds (number) or a Go duration string; empty = the
	// default_ttl setting; "none" or 0 = no expiry.
	TTL any `json:"ttl"`
	// Refresh is auto (default), partial or full.
	Refresh string `json:"refresh"`
}

func (c *core) showImage(ctx context.Context, in showImageInput) (*shown, error) {
	ttl, err := c.resolveTTL(in.TTL)
	if err != nil {
		return nil, err
	}
	refresh, err := parseRefresh(in.Refresh)
	if err != nil {
		return nil, err
	}
	data := in.PNG
	switch {
	case len(in.PNG) > 0 && in.URL != "":
		return nil, &argError{"give either png or url, not both"}
	case len(in.PNG) == 0 && in.URL == "":
		return nil, &argError{"png (base64) or url is required"}
	case in.URL != "":
		if data, err = c.renderer.Fetch(ctx, in.URL); err != nil {
			return nil, &argError{fmt.Sprintf("url %s: %v", in.URL, err)}
		}
	}
	dither := in.Dither == nil || *in.Dither

	w, h := c.panel.Width(), c.panel.Height()
	res, err := c.renderer.Image(data, dither, w, h)
	if err != nil {
		return nil, contentError(err)
	}
	// History keeps the URL (if any) for reference; reshow uses the frame.
	return c.push(res, rendered{kind: contentImage, title: in.Title, source: in.Source, template: in.URL}, ttl, refresh)
}

// contentError turns problems with the pushed content (bad images) into
// caller errors; anything else passes through.
func contentError(err error) error {
	var imgErr *render.ImageError
	if errors.As(err, &imgErr) {
		return &argError{err.Error()}
	}
	return err
}
