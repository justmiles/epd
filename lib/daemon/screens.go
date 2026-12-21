package daemon

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/justmiles/epd/lib/panel"
)

// Screen manager: decides what is on the panel and why.
//
// The current screen is either a push (show_markdown, show_image, reshow), a
// clear, or nil, which means "the baseline slot". The baseline slot is blank
// until baselines exist; baselineFrame is the single place that decides what
// it shows. A push may carry a TTL; when it expires the display returns to
// the baseline slot, never to an earlier push.
//
// Every operation that changes the screen goes through show/clear/expire,
// which update state, persist it and hand the frame to the panel writer.

// screen is what is on the panel and why.
type screen struct {
	kind      string // kindPush or kindClear
	title     string
	source    string
	pushedAt  time.Time
	expiresAt *time.Time
	frame     *panel.Frame
}

// Screen kinds reported by get_status.
const (
	kindNone  = "none" // the baseline slot
	kindPush  = "push"
	kindClear = "clear"
)

// parseTTL accepts a TTL as a number of seconds or a Go duration string
// ("90s", "15m", "2h"). nil or "" means no TTL (stay until replaced).
func parseTTL(v any) (time.Duration, error) {
	var d time.Duration
	switch t := v.(type) {
	case nil:
		return 0, nil
	case string:
		if strings.TrimSpace(t) == "" {
			return 0, nil
		}
		var err error
		if d, err = time.ParseDuration(strings.TrimSpace(t)); err != nil {
			return 0, &argError{fmt.Sprintf("ttl %q: want seconds or a duration like \"90s\", \"15m\", \"2h\"", t)}
		}
	case float64:
		if t > math.MaxInt64/float64(time.Second) {
			return 0, &argError{"ttl is too large"}
		}
		d = time.Duration(t * float64(time.Second))
	default:
		return 0, &argError{fmt.Sprintf("ttl: want seconds or a duration string, got %T", v)}
	}
	if d <= 0 {
		return 0, &argError{"ttl must be positive (omit it to keep the screen until replaced)"}
	}
	return d, nil
}

// baselineFrame is what the baseline slot shows. Caller holds c.mu.
func (c *core) baselineFrame() *panel.Frame {
	return panel.NewFrame(c.panel.Width(), c.panel.Height())
}

// show makes s the current screen, expiring after ttl (0 = never).
// Caller holds c.mu.
func (c *core) showLocked(s *screen, ttl time.Duration) error {
	if ttl > 0 {
		at := s.pushedAt.Add(ttl)
		s.expiresAt = &at
	}
	c.current = s
	c.armExpiryLocked()
	return c.writePanelLocked(s.frame)
}

// armExpiryLocked (re)schedules the TTL timer for the current screen.
func (c *core) armExpiryLocked() {
	if c.expiry != nil {
		c.expiry.Stop()
		c.expiry = nil
	}
	s := c.current
	if s == nil || s.expiresAt == nil {
		return
	}
	c.expiry = c.clock.AfterFunc(s.expiresAt.Sub(c.clock.Now()), func() { c.expire(s) })
}

// expire returns to the baseline slot if s is still the current screen.
func (c *core) expire(s *screen) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current != s {
		return
	}
	c.current = nil
	c.expiry = nil
	if err := c.writePanelLocked(c.baselineFrame()); err != nil {
		logf("expire: %v", err)
	}
}

// clearInput is the clear argument set.
type clearInput struct {
	Source string `json:"source"`
}

// clear blanks the panel until something else is shown.
func (c *core) clear(in clearInput) (status, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	err := c.showLocked(&screen{
		kind:     kindClear,
		source:   in.Source,
		pushedAt: c.clock.Now(),
		frame:    panel.NewFrame(c.panel.Width(), c.panel.Height()),
	}, 0)
	return c.statusLocked(), err
}

// writePanelLocked hands f to the serialized panel queue.
func (c *core) writePanelLocked(f *panel.Frame) error { return c.writer.write(f) }
