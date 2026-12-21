package panel

import "fmt"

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
)

func (m RefreshMode) String() string {
	switch m {
	case Full:
		return "full"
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
