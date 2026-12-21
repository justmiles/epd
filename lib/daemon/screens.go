package daemon

import (
	"fmt"
	"strings"
	"time"

	"github.com/justmiles/epd/lib/panel"
)

// Screen manager: decides what is on the panel and why.
//
// The current screen is either a push (show_markdown, show_image, reshow), a
// clear, or nil, which means "the baseline slot". baselineFrame (baseline.go)
// is the single place that decides what the slot shows: the active
// baseline's last good frame, or blank when none is active. A push may carry a TTL; when it expires the display returns to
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
	frameID   string // id of frame in the store
	historyID string // history entry this screen shows, if any
	// refresh is the caller's refresh hint for putting this screen up
	// ("" = auto). Not persisted: a restart always writes full.
	refresh refreshHint
}

// Screen kinds reported by get_status.
const (
	kindNone     = "none"     // the baseline slot, no baseline active
	kindBaseline = "baseline" // the baseline slot showing the active baseline
	kindPush     = "push"
	kindClear    = "clear"
)

// DefaultPushTTL is the default_ttl `epd serve` starts with: a push sent
// without a ttl (one-off messages, notes from a call) clears itself after
// this long and the display returns to its baseline.
const DefaultPushTTL = 15 * time.Minute

// parseTTL accepts a TTL as a number of seconds or a Go duration string
// ("90s", "15m", "2h"). "none" or 0 means no expiry (stay until replaced).
// set is false when v is nil or "": the caller then applies the default.
func parseTTL(v any) (d time.Duration, set bool, err error) {
	if s, ok := v.(string); v == nil || ok && strings.TrimSpace(s) == "" {
		return 0, false, nil
	}
	if s, ok := v.(string); ok && strings.EqualFold(strings.TrimSpace(s), "none") {
		return 0, true, nil
	}
	if d, err = parseDuration("ttl", v); err != nil {
		return 0, false, err
	}
	if d < 0 {
		return 0, false, &argError{`ttl must not be negative (use "none" to keep the screen until replaced)`}
	}
	return d, true, nil
}

// resolveTTL parses a push's ttl, applying the default_ttl setting when it
// was omitted. 0 means no expiry. Callers must not hold c.mu.
func (c *core) resolveTTL(v any) (time.Duration, error) {
	d, set, err := parseTTL(v)
	if err != nil || set {
		return d, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.defaultTTL, nil
}

// showLocked makes s the current screen, expiring ttl after s.pushedAt
// (0 = never). This is the one path every push-like operation (markdown,
// image, reshow, clear) takes: it persists the screen, arms the TTL and
// queues the frame for the panel. Caller holds c.mu.
func (c *core) showLocked(s *screen, ttl time.Duration) error {
	if ttl > 0 {
		at := s.pushedAt.Add(ttl)
		s.expiresAt = &at
	}
	id, err := c.store.putFrame(s.frame)
	if err != nil {
		return fmt.Errorf("store frame: %w", err)
	}
	s.frameID = id
	prev := c.current
	c.current = s
	if err := c.persistLocked(); err != nil {
		c.current = prev
		return fmt.Errorf("persist screen: %w", err)
	}
	c.armExpiryLocked()
	return c.writePanelLocked(s.frame, s.refresh)
}

// armExpiryLocked (re)schedules the TTL timer for the current screen.
func (c *core) armExpiryLocked() {
	if c.expiry != nil {
		c.expiry.Stop()
		c.expiry = nil
	}
	s := c.current
	if c.closed || s == nil || s.expiresAt == nil {
		return
	}
	c.expiry = c.clock.AfterFunc(s.expiresAt.Sub(c.clock.Now()), func() { c.expire(s) })
}

// expire returns to the baseline slot if s is still the current screen.
func (c *core) expire(s *screen) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.current != s {
		return
	}
	c.expiry = nil
	c.showBaselineLocked()
}

// showBaselineLocked switches to the baseline slot. Caller holds c.mu.
func (c *core) showBaselineLocked() {
	c.current = nil
	if err := c.persistLocked(); err != nil {
		logf("persist screen: %v", err)
	}
	if err := c.writePanelLocked(c.baselineFrame(), refreshAuto); err != nil {
		logf("show baseline: %v", err)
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
func (c *core) writePanelLocked(f *panel.Frame, hint refreshHint) error {
	if c.closed {
		return nil
	}
	return c.writer.write(f, hint)
}

// screenRecord is the persisted form of the current screen (screen.json).
// Kind "none" (or a missing file) is the baseline slot.
type screenRecord struct {
	Kind      string     `json:"kind"`
	Title     string     `json:"title,omitempty"`
	Source    string     `json:"source,omitempty"`
	PushedAt  time.Time  `json:"pushed_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	HistoryID string     `json:"history_id,omitempty"`
	Frame     string     `json:"frame,omitempty"`
}

// persistLocked writes the current screen and history, then drops unreferenced frames.
// Caller holds c.mu.
func (c *core) persistLocked() error {
	rec := screenRecord{Kind: kindNone}
	keep := map[string]bool{}
	if s := c.current; s != nil {
		rec = screenRecord{Kind: s.kind, Title: s.title, Source: s.source,
			PushedAt: s.pushedAt, ExpiresAt: s.expiresAt, HistoryID: s.historyID, Frame: s.frameID}
		keep[s.frameID] = true
	}
	for _, e := range c.history.Entries {
		keep[e.Frame] = true
	}
	if c.baselines.Frame != "" {
		keep[c.baselines.Frame] = true
	}
	if err := c.store.writeJSON(baselinesFile, c.baselines); err != nil {
		return err
	}
	// History first: a crash between the two writes leaves a history that
	// already lists the new screen, never a screen missing from history.
	if err := c.store.writeJSON(historyFile, c.history); err != nil {
		return err
	}
	if err := c.store.writeJSON(screenFile, rec); err != nil {
		return err
	}
	if err := c.store.gcFrames(keep); err != nil {
		logf("gc frames: %v", err)
	}
	return nil
}

// restore redisplays the persisted screen without re-rendering it. A push
// whose TTL passed while the server was down gives way to the baseline
// slot. With nothing persisted the panel is left untouched.
func (c *core) restore() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.restoreSettingsLocked()
	if _, err := c.store.readJSON(historyFile, &c.history); err != nil {
		logf("restore history: %v", err)
		c.history = historyRecord{}
	}
	if _, err := c.store.readJSON(baselinesFile, &c.baselines); err != nil {
		logf("restore baselines: %v", err)
		c.baselines = baselineRecord{}
	}
	if c.baselines.Baselines == nil {
		c.baselines.Baselines = map[string]baselineDef{}
	}
	c.restoreScheduleLocked()
	if id := c.baselines.Frame; id != "" {
		f, err := c.store.frame(id)
		if err != nil {
			logf("restore baseline frame: %v", err)
		}
		c.goodFrame = f
	}
	var rec screenRecord
	ok, err := c.store.readJSON(screenFile, &rec)
	if err != nil || !ok {
		return err
	}
	if rec.Kind == kindNone || (rec.ExpiresAt != nil && !c.clock.Now().Before(*rec.ExpiresAt)) {
		if c.scheduledSwitchLocked() != "" {
			// The schedule moved on while the server was down: leave the
			// panel for applySchedule rather than flash the stale baseline.
			c.current = nil
			return c.persistLocked()
		}
		c.showBaselineLocked()
		return nil
	}
	f, err := c.store.frame(rec.Frame)
	if err != nil {
		c.showBaselineLocked()
		return fmt.Errorf("restore screen: %w", err)
	}
	c.current = &screen{kind: rec.Kind, title: rec.Title, source: rec.Source,
		pushedAt: rec.PushedAt, expiresAt: rec.ExpiresAt, frame: f, frameID: rec.Frame, historyID: rec.HistoryID}
	c.armExpiryLocked()
	return c.writePanelLocked(f, refreshAuto)
}

// close stops all timers; nothing reaches the panel afterwards.
func (c *core) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	if c.expiry != nil {
		c.expiry.Stop()
	}
	if c.tick != nil {
		c.tick.Stop()
	}
	if c.schedTimer != nil {
		c.schedTimer.Stop()
	}
	c.writer.stop()
}
