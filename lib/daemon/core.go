package daemon

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/justmiles/epd/lib/clock"
	"github.com/justmiles/epd/lib/panel"
	"github.com/justmiles/epd/lib/render"
)

// core is the one implementation behind both REST and MCP. Each operation
// takes a plain input struct and returns a plain result or one of the typed
// errors below; adapters only translate.
type core struct {
	panel    panel.Panel
	clock    clock.Clock
	renderer *render.Renderer

	mu      sync.Mutex // serializes panel writes and guards current
	current *screen
}

// screen is what is on the panel and why.
type screen struct {
	kind     string
	title    string
	source   string
	pushedAt time.Time
	frame    *panel.Frame
}

// Screen kinds reported by get_status.
const (
	kindNone = "none"
	kindPush = "push"
)

// panelInfo reports the panel's dimensions.
type panelInfo struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// status is the get_status result.
type status struct {
	Kind     string     `json:"kind"`
	Title    string     `json:"title,omitempty"`
	Source   string     `json:"source,omitempty"`
	PushedAt *time.Time `json:"pushed_at,omitempty"`
	Panel    panelInfo  `json:"panel"`
}

// showMarkdownInput is the show_markdown argument set.
type showMarkdownInput struct {
	Template string `json:"template"`
	Title    string `json:"title"`
	Source   string `json:"source"`
}

// shown is the result of a successful push.
type shown struct {
	Status status
	PNG    []byte
}

// argError is a caller mistake (bad or missing argument).
type argError struct{ msg string }

func (e *argError) Error() string { return e.msg }

// overflowError rejects content taller than the panel.
type overflowError struct {
	OverflowPx int
	Width      int
	Height     int
	Preview    []byte
}

func (e *overflowError) Error() string {
	return fmt.Sprintf("content is %dpx too tall for the %dx%d panel; shorten it and retry (nothing was displayed)",
		e.OverflowPx, e.Width, e.Height)
}

func (c *core) showMarkdown(in showMarkdownInput) (*shown, error) {
	if strings.TrimSpace(in.Template) == "" {
		return nil, &argError{"template is required"}
	}
	w, h := c.panel.Width(), c.panel.Height()
	res, err := c.renderer.Markdown(in.Template, w, h)
	if err != nil {
		return nil, contentError(err)
	}
	return c.push(res, in.Title, in.Source)
}

// push displays a rendered screen as a push. Every push tool (show_markdown,
// show_image) goes through here.
func (c *core) push(res *render.Result, title, source string) (*shown, error) {
	w, h := c.panel.Width(), c.panel.Height()
	if res.OverflowPx > 0 {
		return nil, &overflowError{OverflowPx: res.OverflowPx, Width: w, Height: h, Preview: res.Preview}
	}
	pngData, err := render.EncodePNG(res.Frame)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.panel.Refresh(res.Frame); err != nil {
		return nil, fmt.Errorf("panel refresh: %w", err)
	}
	c.current = &screen{
		kind:     kindPush,
		title:    title,
		source:   source,
		pushedAt: c.clock.Now(),
		frame:    res.Frame,
	}
	return &shown{Status: c.statusLocked(), PNG: pngData}, nil
}

func (c *core) status() status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.statusLocked()
}

func (c *core) statusLocked() status {
	st := status{Kind: kindNone, Panel: panelInfo{Width: c.panel.Width(), Height: c.panel.Height()}}
	if s := c.current; s != nil {
		at := s.pushedAt
		st.Kind, st.Title, st.Source, st.PushedAt = s.kind, s.title, s.source, &at
	}
	return st
}

// display returns the frame currently on the panel as PNG. Before anything
// has been shown it is a blank (white) frame.
func (c *core) display() ([]byte, error) {
	c.mu.Lock()
	f := panel.NewFrame(c.panel.Width(), c.panel.Height())
	if c.current != nil {
		f = c.current.frame
	}
	c.mu.Unlock()
	return render.EncodePNG(f)
}
