package daemon

import (
	"fmt"
	"log"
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

	mu      sync.Mutex // guards everything below
	current *screen    // nil = the baseline slot (see screens.go)
	expiry  clock.Timer
	writer  *panelWriter
	store   *store
	history historyRecord
	closed  bool
}

func newCore(p panel.Panel, clk clock.Clock, st *store, minInterval time.Duration, tuning RefreshTuning) *core {
	c := &core{panel: p, clock: clk, store: st}
	c.writer = &panelWriter{
		panel:       p,
		clock:       clk,
		minInterval: minInterval,
		tuning:      tuning.withDefaults(),
		lock:        func() func() { c.mu.Lock(); return c.mu.Unlock },
	}
	return c
}

// panelInfo reports the panel's dimensions.
type panelInfo struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// status is the get_status result.
type status struct {
	Kind      string     `json:"kind"`
	Title     string     `json:"title,omitempty"`
	Source    string     `json:"source,omitempty"`
	PushedAt  *time.Time `json:"pushed_at,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	HistoryID string     `json:"history_id,omitempty"`
	Panel     panelInfo  `json:"panel"`
}

// showMarkdownInput is the show_markdown argument set.
type showMarkdownInput struct {
	Template string `json:"template"`
	Title    string `json:"title"`
	Source   string `json:"source"`
	// TTL is seconds (number) or a Go duration string; empty = no expiry.
	TTL any `json:"ttl"`
	// Refresh is auto (default), partial or full.
	Refresh string `json:"refresh"`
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

func logf(format string, args ...any) { log.Printf("daemon: "+format, args...) }

func (c *core) showMarkdown(in showMarkdownInput) (*shown, error) {
	if strings.TrimSpace(in.Template) == "" {
		return nil, &argError{"template is required"}
	}
	ttl, err := parseTTL(in.TTL)
	if err != nil {
		return nil, err
	}
	refresh, err := parseRefresh(in.Refresh)
	if err != nil {
		return nil, err
	}
	w, h := c.panel.Width(), c.panel.Height()
	res, err := c.renderer.Markdown(in.Template, w, h)
	if err != nil {
		return nil, contentError(err)
	}
	return c.push(res, rendered{kind: contentMarkdown, title: in.Title, source: in.Source, template: in.Template}, ttl, refresh)
}

// push records a rendered screen in history and displays it as a push,
// with the caller's refresh hint. Every push tool (show_markdown,
// show_image) goes through here.
func (c *core) push(res *render.Result, r rendered, ttl time.Duration, refresh refreshHint) (*shown, error) {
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
	if err := c.pushLocked(r, &screen{pushedAt: c.clock.Now(), frame: res.Frame, refresh: refresh}, ttl); err != nil {
		return nil, err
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
		st.Kind, st.Title, st.Source, st.PushedAt, st.ExpiresAt, st.HistoryID = s.kind, s.title, s.source, &at, s.expiresAt, s.historyID
	}
	return st
}

// display returns the frame physically on the panel as PNG (a push still
// waiting out the minimum interval is not shown yet). Before anything has
// been written it is a blank (white) frame.
func (c *core) display() ([]byte, error) {
	c.mu.Lock()
	f := c.writer.onPanel
	if f == nil {
		f = c.baselineFrame()
	}
	c.mu.Unlock()
	return render.EncodePNG(f)
}
