package mdpng

import (
	"image"
	"regexp"
	"strconv"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// ImageFunc resolves a Markdown image destination (e.g. "icon:clear-day",
// "https://...", "data:...") to the pixels to draw. width is the image's
// {width=N} attribute, or 0 when absent; maxWidth is the horizontal space
// available where the image sits. The returned image is drawn at its own
// size (transparent pixels show the page), so it should be no wider than
// maxWidth. An error aborts the conversion and is returned by Convert
// unchanged, so it should name the image.
type ImageFunc func(dest string, width, maxWidth int) (image.Image, error)

// WithImages enables Markdown images, resolved by fn. Without it images
// render as their alt text.
func WithImages(fn ImageFunc) Option {
	return func(c *config) { c.Images = fn }
}

// widthAttr is the image attribute set from a trailing {width=N}.
const widthAttr = "width"

var imageAttrRe = regexp.MustCompile(`^\{\s*width\s*=\s*(\d+)\s*\}`)

// imageAttrs moves a "{width=N}" written right after an image into the
// image's attributes. goldmark only parses attribute blocks on headings.
type imageAttrs struct{}

func (imageAttrs) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	src := reader.Source()
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		img, ok := n.(*ast.Image)
		if !entering || !ok {
			return ast.WalkContinue, nil
		}
		t, ok := img.NextSibling().(*ast.Text)
		if !ok {
			return ast.WalkContinue, nil
		}
		value := t.Segment.Value(src)
		m := imageAttrRe.FindSubmatchIndex(value)
		if m == nil {
			return ast.WalkContinue, nil
		}
		w, err := strconv.Atoi(string(value[m[2]:m[3]]))
		if err != nil {
			return ast.WalkContinue, nil
		}
		img.SetAttributeString(widthAttr, w)
		t.Segment = t.Segment.WithStart(t.Segment.Start + m[1])
		if t.Segment.Len() == 0 && !t.SoftLineBreak() && !t.HardLineBreak() {
			t.Parent().RemoveChild(t.Parent(), t)
		}
		return ast.WalkSkipChildren, nil
	})
}

type imageKey struct {
	dest            string
	width, maxWidth int
}

// image resolves an image node once per size, recording the first error.
func (r *renderer) image(n *ast.Image, maxWidth int) image.Image {
	width := 0
	if v, ok := n.AttributeString(widthAttr); ok {
		width, _ = v.(int)
	}
	key := imageKey{dest: string(n.Destination), width: width, maxWidth: maxWidth}
	if img, ok := r.images[key]; ok {
		return img
	}
	img, err := r.cfg.Images(key.dest, width, maxWidth)
	if err != nil {
		if r.err == nil {
			r.err = err
		}
		img = nil
	}
	if r.images == nil {
		r.images = map[imageKey]image.Image{}
	}
	r.images[key] = img
	return img
}
