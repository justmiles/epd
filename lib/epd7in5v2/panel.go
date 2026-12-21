package epd7in5v2

import (
	"image"

	"github.com/justmiles/epd/lib/panel"
)

// mode is the controller's current waveform setup.
type mode int

const (
	modeOff     mode = iota // not initialized, or in deep sleep
	modeFull                // full init done
	modePartial             // partial init done
)

// Panel adapts the 7.5" v2 controller to the panel.Panel interface. It
// tracks which init the controller is in and switches as needed, so callers
// can mix Refresh and RefreshPartial freely. Not safe for concurrent use.
type Panel struct {
	c    controller
	mode mode
	// synced reports that OLD RAM matches the screen (a full refresh or
	// clear has run since power-up or sleep), which partial refresh needs.
	synced bool
}

var _ panel.Panel = (*Panel)(nil)

// NewPanel opens the Raspberry Pi HAT GPIO/SPI and returns it as a Panel.
func NewPanel() (*Panel, error) {
	b, err := newRPIBus(17, 25, 8, 24) // RST, DC, CS, BUSY (BCM)
	if err != nil {
		return nil, err
	}
	return newPanel(b, epdWidth, epdHeight), nil
}

func newPanel(b bus, width, height int) *Panel {
	return &Panel{c: controller{bus: b, width: width, height: height}}
}

func (p *Panel) Width() int  { return p.c.width }
func (p *Panel) Height() int { return p.c.height }

func (p *Panel) Init() error {
	p.mode = modeOff
	return p.enter(modeFull)
}

func (p *Panel) enter(m mode) error {
	if p.mode == m {
		return nil
	}
	var err error
	if m == modeFull {
		err = p.c.initFull()
	} else {
		err = p.c.initPartial()
	}
	if err != nil {
		p.mode = modeOff
		return err
	}
	p.mode = m
	return nil
}

func (p *Panel) Refresh(frame *panel.Frame) error {
	if err := panel.CheckSize(p, frame); err != nil {
		return err
	}
	if err := p.enter(modeFull); err != nil {
		return err
	}
	if err := p.c.displayFull(frame.Bits); err != nil {
		return err
	}
	p.synced = true
	return nil
}

// RefreshPartial updates region (widened to whole bytes horizontally) with
// the partial waveform. Before any full refresh it does a full one instead,
// because the controller's OLD RAM does not yet match the screen.
func (p *Panel) RefreshPartial(frame *panel.Frame, region image.Rectangle) error {
	if err := panel.CheckPartial(p, frame, region); err != nil {
		return err
	}
	if !p.synced {
		return p.Refresh(frame)
	}
	if err := p.enter(modePartial); err != nil {
		return err
	}
	return p.c.displayPartial(frame.Bits, region)
}

func (p *Panel) Clear() error {
	if err := p.enter(modeFull); err != nil {
		return err
	}
	if err := p.c.clear(); err != nil {
		return err
	}
	p.synced = true
	return nil
}

func (p *Panel) Sleep() error {
	err := p.c.sleep()
	p.mode, p.synced = modeOff, false
	return err
}
