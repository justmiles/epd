package mdpng

import (
	"fmt"
	"image"
	"strconv"
	"strings"

	"github.com/fogleman/gg"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// The columns block lays out normal Markdown side by side:
//
//	:::columns 2fr 1fr
//	:::col
//	left column Markdown
//	:::col
//	right column Markdown
//	:::
//
// ":::col" starts the next column and a bare ":::" closes the block.
// Widths are fractions ("2fr" or "2"); missing fractions default to 1.
// "gap=N" sets the space between columns in pixels (default 16), e.g.
// ":::columns 256fr 543fr gap=1".
// Content before the first ":::col" belongs to the first column. A line
// starting with ":::" inside a fenced code block in a column still ends the
// column (known limitation).
//
// ":::col invert" draws that column white on black, and the black runs from
// the top of the block to the bottom of the page (a solid side panel).

// KindColumns and KindColumn identify the columns block nodes.
var (
	KindColumns = ast.NewNodeKind("Columns")
	KindColumn  = ast.NewNodeKind("Column")
)

// Columns is a columns block; its children are Column nodes.
type Columns struct {
	ast.BaseBlock
	Fractions []float64
	Gap       float64 // pixels between columns; set by "gap=N", default columnGutter
}

// Kind implements ast.Node.
func (n *Columns) Kind() ast.NodeKind { return KindColumns }

// Dump implements ast.Node.
func (n *Columns) Dump(src []byte, level int) {
	ast.DumpHelper(n, src, level, map[string]string{"Fractions": fmt.Sprint(n.Fractions)}, nil)
}

// Column is one column of a Columns block.
type Column struct {
	ast.BaseBlock
	Invert bool // ":::col invert"
}

// Kind implements ast.Node.
func (n *Column) Kind() ast.NodeKind { return KindColumn }

// Dump implements ast.Node.
func (n *Column) Dump(src []byte, level int) {
	ast.DumpHelper(n, src, level, map[string]string{"Invert": fmt.Sprint(n.Invert)}, nil)
}

// fenceLine reports whether the next line is a ":::" fence and returns
// what follows the colons.
func fenceLine(reader text.Reader) (string, bool) {
	line, _ := reader.PeekLine()
	s := strings.TrimSpace(string(line))
	if !strings.HasPrefix(s, ":::") {
		return "", false
	}
	return strings.TrimSpace(s[3:]), true
}

func consumeLine(reader text.Reader) {
	line, _ := reader.PeekLine()
	reader.Advance(len(line))
}

type columnsParser struct{}

func (columnsParser) Trigger() []byte { return []byte{':'} }

func (columnsParser) Open(_ ast.Node, reader text.Reader, _ parser.Context) (ast.Node, parser.State) {
	rest, ok := fenceLine(reader)
	if !ok {
		return nil, parser.NoChildren
	}
	args, ok := strings.CutPrefix(rest, "columns")
	if !ok || (args != "" && args[0] != ' ' && args[0] != '\t') {
		return nil, parser.NoChildren
	}
	n := &Columns{Gap: columnGutter}
	for _, f := range strings.Fields(args) {
		if g, ok := strings.CutPrefix(f, "gap="); ok {
			if v, err := strconv.ParseFloat(g, 64); err == nil && v >= 0 {
				n.Gap = v
			}
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSuffix(f, "fr"), 64)
		if err != nil || v <= 0 {
			v = 1
		}
		n.Fractions = append(n.Fractions, v)
	}
	consumeLine(reader)
	return n, parser.HasChildren
}

func (columnsParser) Continue(_ ast.Node, reader text.Reader, _ parser.Context) parser.State {
	if rest, ok := fenceLine(reader); ok && rest == "" {
		consumeLine(reader)
		return parser.Close
	}
	return parser.Continue | parser.HasChildren
}

func (columnsParser) Close(ast.Node, text.Reader, parser.Context) {}
func (columnsParser) CanInterruptParagraph() bool                 { return true }
func (columnsParser) CanAcceptIndentedLine() bool                 { return false }

type columnParser struct{}

func (columnParser) Trigger() []byte { return []byte{':'} }

func (columnParser) Open(parent ast.Node, reader text.Reader, _ parser.Context) (ast.Node, parser.State) {
	rest, ok := fenceLine(reader)
	if !ok || parent.Kind() != KindColumns {
		return nil, parser.NoChildren
	}
	col := &Column{}
	switch strings.Join(strings.Fields(rest), " ") {
	case "col":
	case "col invert":
		col.Invert = true
	default:
		return nil, parser.NoChildren
	}
	consumeLine(reader)
	return col, parser.HasChildren
}

func (columnParser) Continue(_ ast.Node, reader text.Reader, _ parser.Context) parser.State {
	if _, ok := fenceLine(reader); ok {
		return parser.Close // ":::col" or ":::" ends this column; the parent consumes it
	}
	return parser.Continue | parser.HasChildren
}

func (columnParser) Close(ast.Node, text.Reader, parser.Context) {}
func (columnParser) CanInterruptParagraph() bool                 { return true }
func (columnParser) CanAcceptIndentedLine() bool                 { return false }

// columnsFixup moves blocks written before the first ":::col" into an
// implicit first column, so every child of Columns is a Column.
type columnsFixup struct{}

func (columnsFixup) Transform(doc *ast.Document, _ text.Reader, _ parser.Context) {
	var blocks []*Columns
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if c, ok := n.(*Columns); ok && entering {
			blocks = append(blocks, c)
		}
		return ast.WalkContinue, nil
	})
	for _, c := range blocks {
		var stray *Column
		for child := c.FirstChild(); child != nil; {
			next := child.NextSibling()
			if child.Kind() != KindColumn {
				if stray == nil {
					stray = &Column{}
					c.InsertBefore(c, c.FirstChild(), stray)
				}
				c.RemoveChild(c, child)
				stray.AppendChild(stray, child)
			}
			child = next
		}
	}
}

// columnGutter is the space between columns, in pixels.
const columnGutter = 16

// renderColumns lays each column out in its share of the width, starting at
// the same y; the block is as tall as its tallest column.
func (r *renderer) renderColumns(n *Columns, dc *gg.Context, contentWidth float64, measureOnly bool) {
	var cols []ast.Node
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		cols = append(cols, c)
	}
	if len(cols) == 0 {
		return
	}
	fr := make([]float64, len(cols))
	sum := 0.0
	for i := range cols {
		fr[i] = 1
		if i < len(n.Fractions) {
			fr[i] = n.Fractions[i]
		}
		sum += fr[i]
	}
	indent := float64(r.listDepth)*20 + float64(r.blockquote)*20
	avail := contentWidth - indent - n.Gap*float64(len(cols)-1)

	left, top := r.left, r.top
	listDepth, blockquote, listIndex := r.listDepth, r.blockquote, r.listIndex
	startY, bottom := r.y, r.y
	x := r.left + indent
	for i, col := range cols {
		w := avail * fr[i] / sum
		r.left, r.top, r.y = x, startY, startY
		r.listDepth, r.blockquote, r.listIndex = 0, 0, nil
		r.walkNode(col, dc, w, measureOnly)
		if c, ok := col.(*Column); ok && c.Invert && !measureOnly {
			// Inverted once the page is drawn, down to its bottom (render).
			r.inverted = append(r.inverted, image.Rect(int(x), int(startY), int(x+w+0.5), 0))
		}
		bottom = max(bottom, r.y)
		x += w + n.Gap
	}
	r.left, r.top = left, top
	r.listDepth, r.blockquote, r.listIndex = listDepth, blockquote, listIndex
	r.y = bottom
	r.loadFont(dc, false, false)
}

// invertAreas inverts the colours of every ":::col invert" area, from the
// top of its block to the bottom of the page.
func (r *renderer) invertAreas(dc *gg.Context, pageHeight int) {
	img, ok := dc.Image().(*image.RGBA)
	if !ok {
		return
	}
	for _, a := range r.inverted {
		a.Max.Y = pageHeight
		a = a.Intersect(img.Bounds())
		for y := a.Min.Y; y < a.Max.Y; y++ {
			row := img.Pix[img.PixOffset(a.Min.X, y):img.PixOffset(a.Max.X, y)]
			for i := 0; i < len(row); i += 4 {
				row[i], row[i+1], row[i+2] = 255-row[i], 255-row[i+1], 255-row[i+2]
			}
		}
	}
}
