package panel

import (
	"image"
	"sync"
)

// Write is one recorded panel update.
type Write struct {
	Mode  RefreshMode
	Frame *Frame
	// Region is the area refreshed by a Partial write (zero for Full).
	Region image.Rectangle
}

// Fake is an in-memory Panel that records every frame written to it. It is
// safe for concurrent use and intended for tests in any package.
type Fake struct {
	width, height int

	mu     sync.Mutex
	writes []Write
	asleep bool
	inits  int
}

var _ Panel = (*Fake)(nil)

// NewFake returns a Fake panel with the given resolution.
func NewFake(width, height int) *Fake {
	return &Fake{width: width, height: height}
}

func (f *Fake) Width() int  { return f.width }
func (f *Fake) Height() int { return f.height }

func (f *Fake) Init() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asleep = false
	f.inits++
	return nil
}

func (f *Fake) Refresh(frame *Frame) error {
	if err := CheckSize(f, frame); err != nil {
		return err
	}
	f.record(Write{Mode: Full}, frame)
	return nil
}

// RefreshPartial records a partial refresh of region; the recorded Frame is
// the whole new frame.
func (f *Fake) RefreshPartial(frame *Frame, region image.Rectangle) error {
	if err := CheckPartial(f, frame, region); err != nil {
		return err
	}
	f.record(Write{Mode: Partial, Region: region}, frame)
	return nil
}

// Clear records a full refresh of an all-white frame.
func (f *Fake) Clear() error {
	f.record(Write{Mode: Full}, NewFrame(f.width, f.height))
	return nil
}

func (f *Fake) Sleep() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asleep = true
	return nil
}

func (f *Fake) record(w Write, frame *Frame) {
	w.Frame = &Frame{Width: frame.Width, Height: frame.Height, Bits: append([]byte(nil), frame.Bits...)}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes = append(f.writes, w)
}

// Writes returns every recorded write, oldest first.
func (f *Fake) Writes() []Write {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Write(nil), f.writes...)
}

// Last returns the most recently written frame, or nil if none.
func (f *Fake) Last() *Frame {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.writes) == 0 {
		return nil
	}
	return f.writes[len(f.writes)-1].Frame
}

// Asleep reports whether Sleep was called since the last Init.
func (f *Fake) Asleep() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asleep
}

// Inits reports how many times Init was called.
func (f *Fake) Inits() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.inits
}
