package render

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"  // decode GIF image sources
	_ "image/jpeg" // decode JPEG image sources
	_ "image/png"  // decode PNG image sources
	"net/url"
	"strings"

	xdraw "golang.org/x/image/draw"
)

// onebit is the panel palette: index 0 white, index 1 black.
var onebit = color.Palette{color.White, color.Black}

// FitWidth scales img to width (its natural width when width is 0), no
// wider than maxWidth (when positive), keeping the aspect ratio.
func FitWidth(img image.Image, width, maxWidth int) image.Image {
	b := img.Bounds()
	w := width
	if w <= 0 {
		w = b.Dx()
	}
	if maxWidth > 0 {
		w = min(w, maxWidth)
	}
	h := max(1, int(float64(b.Dy())*float64(w)/float64(b.Dx())+0.5))
	return scale(img, w, h)
}

func scale(img image.Image, w, h int) image.Image {
	b := img.Bounds()
	if b.Dx() == w && b.Dy() == h {
		return img
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
	return dst
}

// Dither converts img to 1-bit with Floyd-Steinberg error diffusion, after
// flattening any transparency onto white. Use it for photographic sources at
// their final size; line art reads better left to the threshold conversion.
func Dither(img image.Image) *image.Paletted {
	b := img.Bounds()
	flat := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(flat, flat.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), img, b.Min, draw.Over)
	dst := image.NewPaletted(flat.Bounds(), onebit)
	draw.FloydSteinberg.Draw(dst, dst.Bounds(), flat, image.Point{})
	return dst
}

// decodeRaster decodes PNG, JPEG or GIF bytes.
func decodeRaster(data []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	return img, nil
}

// rasterImage fits and dithers a decoded raster for a Markdown image.
func rasterImage(data []byte, req ImageRequest) (image.Image, error) {
	img, err := decodeRaster(data)
	if err != nil {
		return nil, err
	}
	return Dither(FitWidth(img, req.Width, req.MaxWidth)), nil
}

func dataScheme(req ImageRequest) (image.Image, error) {
	data, err := decodeDataURI(req.Raw)
	if err != nil {
		return nil, err
	}
	return rasterImage(data, req)
}

// decodeDataURI returns the payload of data:[<mediatype>][;base64],<data>.
func decodeDataURI(uri string) ([]byte, error) {
	rest, ok := strings.CutPrefix(uri, "data:")
	if !ok {
		return nil, errors.New("not a data: URI")
	}
	meta, payload, ok := strings.Cut(rest, ",")
	if !ok {
		return nil, errors.New("data: URI has no comma before the data")
	}
	if strings.HasSuffix(strings.ToLower(meta), ";base64") {
		payload = strings.TrimRight(payload, "=")
		data, err := base64.RawStdEncoding.DecodeString(payload)
		if err != nil {
			data, err = base64.RawURLEncoding.DecodeString(payload)
		}
		if err != nil {
			return nil, fmt.Errorf("data: URI base64: %w", err)
		}
		return data, nil
	}
	s, err := url.PathUnescape(payload)
	if err != nil {
		return nil, fmt.Errorf("data: URI: %w", err)
	}
	return []byte(s), nil
}
