package mdpng

import (
	"fmt"
	"sync"

	"github.com/golang/freetype/truetype"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

// fontStyle selects one of the embedded Go fonts.
type fontStyle int

const (
	styleRegular fontStyle = iota
	styleBold
	styleItalic
	styleBoldItalic
	styleMono
	numFontStyles
)

var fontTTFs = [numFontStyles][]byte{
	styleRegular:    goregular.TTF,
	styleBold:       gobold.TTF,
	styleItalic:     goitalic.TTF,
	styleBoldItalic: gobolditalic.TTF,
	styleMono:       gomono.TTF,
}

var (
	parsedFontsOnce sync.Once
	parsedFonts     [numFontStyles]*truetype.Font
)

// embeddedFont returns the parsed embedded font for a style. The TTFs are
// compiled into the binary, so a parse failure is a programming error.
func embeddedFont(s fontStyle) *truetype.Font {
	parsedFontsOnce.Do(func() {
		for i, data := range fontTTFs {
			f, err := truetype.Parse(data)
			if err != nil {
				panic(fmt.Sprintf("mdpng: parse embedded font %d: %v", i, err))
			}
			parsedFonts[i] = f
		}
	})
	return parsedFonts[s]
}

func fontStyleFor(bold, italic, mono bool) fontStyle {
	switch {
	case mono:
		return styleMono
	case bold && italic:
		return styleBoldItalic
	case bold:
		return styleBold
	case italic:
		return styleItalic
	default:
		return styleRegular
	}
}

type faceKey struct {
	style fontStyle
	size  float64
}

// face returns a cached font.Face for the style and size. Faces are not
// safe for concurrent use, so the cache lives on the renderer.
func (r *renderer) face(s fontStyle, size float64) font.Face {
	k := faceKey{s, size}
	if f, ok := r.faces[k]; ok {
		return f
	}
	if r.faces == nil {
		r.faces = map[faceKey]font.Face{}
	}
	f := truetype.NewFace(embeddedFont(s), &truetype.Options{Size: size, Hinting: font.HintingFull})
	r.faces[k] = f
	return f
}
