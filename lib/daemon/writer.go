package daemon

import (
	"fmt"
	"image"
	"time"

	"github.com/justmiles/epd/lib/clock"
	"github.com/justmiles/epd/lib/panel"
)

// DefaultMinInterval is the default minimum time between panel writes.
const DefaultMinInterval = 30 * time.Second

// refreshHint is a caller's choice of refresh mode for a screen.
type refreshHint string

const (
	refreshAuto    refreshHint = "auto"    // partial when the change is small, else full
	refreshPartial refreshHint = "partial" // partial refresh of the changed region
	refreshFull    refreshHint = "full"    // full refresh (with the e-ink flash)
)

// parseRefresh validates a refresh hint; "" means auto.
func parseRefresh(s string) (refreshHint, error) {
	switch h := refreshHint(s); h {
	case "":
		return refreshAuto, nil
	case refreshAuto, refreshPartial, refreshFull:
		return h, nil
	default:
		return "", &argError{fmt.Sprintf("refresh %q: want auto, partial or full", s)}
	}
}

// RefreshTuning controls how the auto refresh hint picks partial or full,
// and when ghosting is cleared with a forced full refresh.
type RefreshTuning struct {
	// PartialMaxArea is the largest changed area, as a fraction of the
	// panel, that auto refreshes partially (default 0.30).
	PartialMaxArea float64
	// FullEvery forces a full refresh after this many consecutive partial
	// refreshes (default 10).
	FullEvery int
	// FullMaxAge forces a full refresh once the last one is this old
	// (default 4h).
	FullMaxAge time.Duration
}

// DefaultRefreshTuning is the tuning used for any zero field.
var DefaultRefreshTuning = RefreshTuning{PartialMaxArea: 0.30, FullEvery: 10, FullMaxAge: 4 * time.Hour}

func (t RefreshTuning) withDefaults() RefreshTuning {
	d := DefaultRefreshTuning
	if t.PartialMaxArea <= 0 {
		t.PartialMaxArea = d.PartialMaxArea
	}
	if t.FullEvery <= 0 {
		t.FullEvery = d.FullEvery
	}
	if t.FullMaxAge <= 0 {
		t.FullMaxAge = d.FullMaxAge
	}
	return t
}

// panelWriter is the single serialized queue in front of the panel. Writes
// at least minInterval apart go straight through; anything sooner waits for
// the interval to elapse, and pending writes collapse to the newest frame.
// At flush time it picks the refresh mode (see mode). All methods are
// called with core.mu held (the flush timer takes it).
type panelWriter struct {
	panel       panel.Panel
	clock       clock.Clock
	minInterval time.Duration
	// tuning is read at each flush. set_settings updates it under core.mu
	// (applySettingsLocked); it must already have defaults applied.
	tuning RefreshTuning
	lock   func() (unlock func())

	lastWrite   time.Time
	pending     *panel.Frame
	pendingHint refreshHint
	timer       clock.Timer
	onPanel     *panel.Frame // what the panel is showing; nil before the first write
	lastFull    time.Time    // when the last full refresh ran
	partials    int          // partial refreshes since the last full one
}

// write queues f, replacing any pending frame. A coalesced full hint is
// kept: a caller that asked for a full refresh gets one even if a newer
// frame replaces theirs.
func (w *panelWriter) write(f *panel.Frame, hint refreshHint) error {
	if w.pending != nil && w.pendingHint == refreshFull {
		hint = refreshFull
	}
	w.pending, w.pendingHint = f, hint
	if w.timer != nil {
		return nil // a flush is already scheduled; it will pick up f
	}
	if wait := w.lastWrite.Add(w.minInterval).Sub(w.clock.Now()); !w.lastWrite.IsZero() && wait > 0 {
		w.timer = w.clock.AfterFunc(wait, w.flushFromTimer)
		return nil
	}
	return w.flush()
}

// stop cancels a scheduled flush, dropping any pending frame.
func (w *panelWriter) stop() {
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.pending = nil
}

func (w *panelWriter) flushFromTimer() {
	defer w.lock()()
	w.timer = nil
	_ = w.flush() // logged by flush
}

func (w *panelWriter) flush() error {
	f, hint := w.pending, w.pendingHint
	w.pending = nil
	if f == nil {
		return nil
	}
	mode, region, ok := w.mode(f, hint)
	if !ok {
		return nil // already showing
	}
	now := w.clock.Now()
	w.lastWrite = now
	var err error
	if mode == panel.Full {
		err = w.panel.Refresh(f)
	} else {
		err = w.panel.RefreshPartial(f, region)
	}
	if err != nil {
		err = fmt.Errorf("panel %v refresh: %w", mode, err)
		logf("%v", err)
		return err
	}
	if mode == panel.Full {
		w.lastFull, w.partials = now, 0
	} else {
		w.partials++
	}
	w.onPanel = f
	return nil
}

// mode picks how to put f on the panel: a full refresh, or a partial one of
// region. ok is false when f is already showing (unless a full refresh was
// asked for). The first write is always full (the panel's contents are
// unknown) and full is always honoured. Once ghosting is due to be cleared
// (FullEvery consecutive partials, or the last full is FullMaxAge old) the
// write is full whatever the hint. Otherwise partial is honoured, and auto
// goes partial for a change under PartialMaxArea.
func (w *panelWriter) mode(f *panel.Frame, hint refreshHint) (mode panel.RefreshMode, region image.Rectangle, ok bool) {
	if w.onPanel == nil || hint == refreshFull {
		return panel.Full, image.Rectangle{}, true
	}
	region = changedRegion(w.onPanel, f)
	if region.Empty() {
		return panel.Full, region, false
	}
	t := w.tuning
	if ghosted := w.partials >= t.FullEvery || !w.clock.Now().Before(w.lastFull.Add(t.FullMaxAge)); ghosted {
		return panel.Full, image.Rectangle{}, true
	}
	small := float64(region.Dx()*region.Dy()) < t.PartialMaxArea*float64(f.Width*f.Height)
	if hint == refreshPartial || small {
		return panel.Partial, region, true
	}
	return panel.Full, image.Rectangle{}, true
}

// changedRegion is the bounding box of the pixels that differ between a and
// b (same size); empty when they are identical.
func changedRegion(a, b *panel.Frame) image.Rectangle {
	var r image.Rectangle
	stride := (a.Width + 7) / 8
	for y := 0; y < a.Height; y++ {
		row := y * stride
		for i := 0; i < stride; i++ {
			d := a.Bits[row+i] ^ b.Bits[row+i]
			if d == 0 {
				continue
			}
			for bit := 0; bit < 8; bit++ {
				if x := i*8 + bit; d&(0x80>>bit) != 0 && x < a.Width {
					r = r.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
	}
	return r
}
