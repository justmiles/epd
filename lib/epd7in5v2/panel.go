package epd7in5v2

import "github.com/justmiles/epd/lib/panel"

// Panel adapts the 7.5" v2 driver to the panel.Panel interface.
type Panel struct {
	epd *EPD
}

var _ panel.Panel = (*Panel)(nil)

// NewPanel opens the Raspberry Pi HAT GPIO/SPI and returns it as a Panel.
func NewPanel() (*Panel, error) {
	e, err := NewRaspberryPiHat()
	if err != nil {
		return nil, err
	}
	return &Panel{epd: e}, nil
}

func (p *Panel) Width() int  { return p.epd.Width }
func (p *Panel) Height() int { return p.epd.Height }

func (p *Panel) Init() error {
	p.epd.HardwareInit()
	return nil
}

func (p *Panel) Refresh(frame *panel.Frame) error {
	if err := panel.CheckSize(p, frame); err != nil {
		return err
	}
	p.epd.Display(frame.Bits)
	return nil
}

func (p *Panel) Clear() error {
	p.epd.Clear()
	return nil
}

func (p *Panel) Sleep() error {
	p.epd.Sleep()
	return nil
}
