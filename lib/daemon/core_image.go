package daemon

import (
	"context"
	"errors"
	"fmt"

	"github.com/justmiles/epd/lib/render"
)

// newRenderer builds the renderer shared by every screen. Extra Markdown
// image schemes (e.g. widget:) are registered here with render.WithScheme.
func newRenderer(opts Options) *render.Renderer {
	var ro []render.Option
	if opts.HTTPClient != nil {
		ro = append(ro, render.WithHTTPClient(opts.HTTPClient))
	}
	return render.New(ro...)
}

// showImageInput is the show_image argument set. Exactly one of PNG and URL
// is required; Dither defaults to true.
type showImageInput struct {
	PNG    []byte `json:"png"`
	URL    string `json:"url"`
	Dither *bool  `json:"dither"`
	Title  string `json:"title"`
	Source string `json:"source"`
	// TTL is seconds (number) or a Go duration string; empty = no expiry.
	TTL any `json:"ttl"`
	// Refresh is auto (default), partial or full.
	Refresh string `json:"refresh"`
}

func (c *core) showImage(ctx context.Context, in showImageInput) (*shown, error) {
	ttl, err := parseTTL(in.TTL)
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
