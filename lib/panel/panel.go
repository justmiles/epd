package panel

import (
	"fmt"
	"image"
)

// Panel is the hardware seam: everything above it talks to the display only
// through these methods and never assumes a fixed resolution.
type Panel interface {
	// Width and Height report the panel's resolution in pixels.
	Width() int
	Height() int

	// Init initializes the panel, waking it from sleep.
	Init() error

	// Refresh performs a full refresh showing frame, which must match the
	// panel's dimensions.
	Refresh(frame *Frame) error

	// RefreshPartial updates only region of the panel to match frame, without
	// a full-screen flash. frame is the complete new frame (panel-sized);
	// pixels outside region are assumed unchanged. Drivers may widen region
	// to their hardware alignment. Callers are responsible for clearing
	// ghosting with a periodic full Refresh.
	RefreshPartial(frame *Frame, region image.Rectangle) error

	// Clear blanks the panel to white.
	Clear() error

	// Sleep puts the panel into its low-power state.
	Sleep() error
}

// RefreshMode is how a frame was put on the panel.
type RefreshMode int

const (
	// Full redraws the entire panel.
	Full RefreshMode = iota
	// Partial redraws one region without a full-screen flash.
	Partial
)

func (m RefreshMode) String() string {
	switch m {
	case Full:
		return "full"
	case Partial:
		return "partial"
	default:
		return fmt.Sprintf("RefreshMode(%d)", int(m))
	}
}

// CheckSize returns an error if frame does not match the panel's dimensions.
func CheckSize(p Panel, frame *Frame) error {
	if frame.Width != p.Width() || frame.Height != p.Height() {
		return fmt.Errorf("frame is %dx%d, panel is %dx%d", frame.Width, frame.Height, p.Width(), p.Height())
	}
	return nil
}

// CheckPartial returns an error if frame does not match the panel or region
// is empty or extends outside it.
func CheckPartial(p Panel, frame *Frame, region image.Rectangle) error {
	if err := CheckSize(p, frame); err != nil {
		return err
	}
	if region.Empty() || !region.In(image.Rect(0, 0, p.Width(), p.Height())) {
		return fmt.Errorf("partial region %v is empty or outside the %dx%d panel", region, p.Width(), p.Height())
	}
	return nil
}
