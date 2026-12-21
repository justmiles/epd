package daemon

import (
	"fmt"
	"time"

	"github.com/justmiles/epd/lib/clock"
	"github.com/justmiles/epd/lib/panel"
)

// DefaultMinInterval is the default minimum time between panel writes.
const DefaultMinInterval = 30 * time.Second

// panelWriter is the single serialized queue in front of the panel. Writes
// at least minInterval apart go straight through; anything sooner waits for
// the interval to elapse, and pending writes collapse to the newest frame.
// All methods are called with core.mu held (the flush timer takes it).
type panelWriter struct {
	panel       panel.Panel
	clock       clock.Clock
	minInterval time.Duration
	lock        func() (unlock func())

	lastWrite time.Time
	pending   *panel.Frame
	timer     clock.Timer
	onPanel   *panel.Frame // what the panel is showing; nil before the first write
}

// write queues f, replacing any pending frame.
func (w *panelWriter) write(f *panel.Frame) error {
	w.pending = f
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
	f := w.pending
	w.pending = nil
	if f == nil {
		return nil
	}
	w.lastWrite = w.clock.Now()
	if err := w.panel.Refresh(f); err != nil {
		err = fmt.Errorf("panel refresh: %w", err)
		logf("%v", err)
		return err
	}
	w.onPanel = f
	return nil
}
