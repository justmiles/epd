package render

import (
	"fmt"
	"image"
	"net/url"
	"slices"
	"strings"

	"github.com/justmiles/epd/lib/icons"
)

// ImageRequest is one Markdown image reference, e.g.
// ![alt](widget:calendar?size=300x200){width=300}.
type ImageRequest struct {
	// URL is the parsed destination. For opaque schemes such as icon: and
	// widget: the name is URL.Opaque and parameters are URL.Query().
	URL *url.URL
	// Raw is the destination exactly as written.
	Raw string
	// Width is the {width=N} attribute, or 0 when absent.
	Width int
	// MaxWidth is the horizontal space available where the image sits.
	MaxWidth int
}

// SchemeFunc draws the image for one scheme. The result is drawn as-is
// (transparent pixels show the white page) and then converted to 1-bit by
// threshold, so line art should be returned as is and photographic sources
// should be passed through Dither first. Keep it no wider than
// req.MaxWidth; FitWidth helps.
type SchemeFunc func(req ImageRequest) (image.Image, error)

// ImageError is a problem with an image in the content (unknown scheme or
// icon, fetch failure, undecodable data). It is the content author's to fix.
type ImageError struct {
	Ref string // the destination, shortened for display
	Err error
}

func (e *ImageError) Error() string { return fmt.Sprintf("image %s: %v", e.Ref, e.Err) }
func (e *ImageError) Unwrap() error { return e.Err }

// defaultIconWidth is used for icon: images without {width=N}.
const defaultIconWidth = 48

func (r *Renderer) resolveImage(dest string, width, maxWidth int) (image.Image, error) {
	img, err := r.resolve(dest, width, maxWidth)
	if err != nil {
		return nil, &ImageError{Ref: shorten(dest), Err: err}
	}
	return img, nil
}

func (r *Renderer) resolve(dest string, width, maxWidth int) (image.Image, error) {
	u, err := url.Parse(dest)
	if err != nil {
		return nil, err
	}
	fn, ok := r.schemes[strings.ToLower(u.Scheme)]
	if !ok {
		return nil, fmt.Errorf("unsupported image scheme %q (use %s)", u.Scheme, r.schemeList())
	}
	return fn(ImageRequest{URL: u, Raw: dest, Width: width, MaxWidth: maxWidth})
}

func (r *Renderer) schemeList() string {
	var names []string
	for n := range r.schemes {
		names = append(names, n+":")
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}

func iconScheme(req ImageRequest) (image.Image, error) {
	w := req.Width
	if w <= 0 {
		w = defaultIconWidth
	}
	if req.MaxWidth > 0 {
		w = min(w, req.MaxWidth)
	}
	return icons.Render(req.URL.Opaque, w)
}

func shorten(s string) string {
	const n = 64
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
