// Package render turns screen content into a panel-sized 1-bit frame and a
// report of how it fit.
//
// A Renderer holds what rendering needs beyond the content itself: the
// image schemes Markdown images may use (icon:, https:, data:, plus any
// registered with WithScheme, e.g. widget:) and the cache for fetched
// images. Text is converted to 1-bit by threshold; photographic image
// sources are dithered (Floyd-Steinberg) at their final size.
package render

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"time"

	mdpng "github.com/justmiles/epd/lib/md-png"
	"github.com/justmiles/epd/lib/panel"
)

// Result is a rendered screen.
type Result struct {
	// Frame is the panel-sized 1-bit frame. Content beyond the panel height
	// is cropped; check OverflowPx before displaying it.
	Frame *panel.Frame
	// OverflowPx is how many pixels the content's natural height exceeds
	// the panel height (0 when it fits).
	OverflowPx int
	// Preview is a PNG of the content at its natural height, 1-bit, so an
	// overflowing render can be inspected in full.
	Preview []byte
}

// Renderer renders content. It is safe for concurrent use.
type Renderer struct {
	schemes map[string]SchemeFunc
	client  *http.Client
	timeout time.Duration
	cache   *fetchCache
}

// Option configures a Renderer.
type Option func(*Renderer)

// WithScheme registers (or replaces) the handler for a Markdown image
// scheme, named without the colon (e.g. "widget").
func WithScheme(name string, fn SchemeFunc) Option {
	return func(r *Renderer) { r.schemes[name] = fn }
}

// WithHTTPClient sets the client used to fetch https: images.
func WithHTTPClient(c *http.Client) Option {
	return func(r *Renderer) { r.client = c }
}

// WithFetchTimeout bounds each https: image fetch (default 10s).
func WithFetchTimeout(d time.Duration) Option {
	return func(r *Renderer) { r.timeout = d }
}

// New builds a Renderer with the built-in image schemes.
func New(opts ...Option) *Renderer {
	r := &Renderer{
		client:  http.DefaultClient,
		timeout: 10 * time.Second,
		cache:   newFetchCache(),
	}
	r.schemes = map[string]SchemeFunc{
		"icon":  iconScheme,
		"data":  dataScheme,
		"https": r.httpsScheme,
	}
	for _, o := range opts {
		o(r)
	}
	return r
}

var defaultRenderer = New()

// Markdown renders with a default Renderer. See Renderer.Markdown.
func Markdown(src string, width, height int) (*Result, error) {
	return defaultRenderer.Markdown(src, width, height)
}

// Markdown renders GitHub Flavored Markdown (plus images and the columns
// block) at the panel width, measuring its natural height to detect
// overflow. Problems with images in the content are *ImageError.
func (r *Renderer) Markdown(src string, width, height int) (*Result, error) {
	var buf bytes.Buffer
	err := mdpng.Convert([]byte(src), &buf, mdpng.WithWidth(width), mdpng.WithMinHeight(height), mdpng.WithImages(r.resolveImage))
	if err != nil {
		return nil, fmt.Errorf("render markdown: %w", err)
	}
	img, err := png.Decode(&buf)
	if err != nil {
		return nil, fmt.Errorf("render markdown: %w", err)
	}

	natural := img.Bounds().Dy()
	full := whiteCanvas(width, max(natural, height))
	draw.Draw(full, img.Bounds().Sub(img.Bounds().Min), img, img.Bounds().Min, draw.Src)

	res := &Result{Frame: panel.FromImage(full, width, height)}
	if natural > height {
		res.OverflowPx = natural - height
	}
	preview := panel.FromImage(full, width, max(natural, height))
	if res.Preview, err = EncodePNG(preview); err != nil {
		return nil, err
	}
	return res, nil
}

// EncodePNG encodes a frame as a 1-bit PNG.
func EncodePNG(f *panel.Frame) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, f.Image()); err != nil {
		return nil, fmt.Errorf("encode png: %w", err)
	}
	return buf.Bytes(), nil
}

func whiteCanvas(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	return img
}
