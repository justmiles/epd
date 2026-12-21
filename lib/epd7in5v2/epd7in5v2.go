// Package epd7in5v2 drives the Waveshare 7.5" V2 e-paper panel (800x480,
// UC8179-class controller).
//
// Command sequences follow Waveshare's reference drivers:
// https://github.com/waveshareteam/e-Paper/blob/master/RaspberryPi_JetsonNano/c/lib/e-Paper/EPD_7in5_V2.c
// and (for the partial window math, which is buggy in C)
// https://github.com/waveshareteam/e-Paper/blob/master/RaspberryPi_JetsonNano/python/lib/waveshare_epd/epd7in5_V2.py
package epd7in5v2

import "image"

const (
	epdWidth  int = 800
	epdHeight int = 480

	panelSetting               byte = 0x00
	powerSetting               byte = 0x01
	powerOff                   byte = 0x02
	powerOn                    byte = 0x04
	boosterSoftStart           byte = 0x06
	deepSleep                  byte = 0x07
	dataStartTransmission1     byte = 0x10 // OLD RAM
	displayRefresh             byte = 0x12
	dataStartTransmission2     byte = 0x13 // NEW RAM
	dualSPI                    byte = 0x15
	vcomAndDataIntervalSetting byte = 0x50
	tconSetting                byte = 0x60
	resolutionSetting          byte = 0x61
	getStatus                  byte = 0x71
	partialWindow              byte = 0x90
	partialIn                  byte = 0x91
	partialOut                 byte = 0x92
	cascadeSetting             byte = 0xE0
	forceTemperature           byte = 0xE5
)

// bus is the hardware seam under the controller: reset line, command/data
// writes over SPI, and the BUSY line.
type bus interface {
	// Reset pulses the reset line.
	Reset()
	// Command sends one command byte (DC low).
	Command(c byte)
	// Data sends data bytes for the preceding command (DC high).
	Data(d ...byte)
	// WaitIdle blocks until the controller releases BUSY.
	WaitIdle() error
}

// controller speaks the panel's command set over a bus. Frames are packed
// 1-bit rows, MSB first, with a set bit meaning black.
type controller struct {
	bus           bus
	width, height int
}

// initFull is EPD_7IN5_V2_Init: OTP waveform for a full refresh.
func (c *controller) initFull() error {
	b := c.bus
	b.Reset()
	b.Command(powerSetting)
	b.Data(0x07, 0x07, 0x3F, 0x3F) // VGH=20V, VGL=-20V, VDH=15V, VDL=-15V
	b.Command(boosterSoftStart)
	b.Data(0x17, 0x17, 0x28, 0x17)
	b.Command(powerOn)
	if err := b.WaitIdle(); err != nil {
		return err
	}
	b.Command(panelSetting)
	b.Data(0x1F) // KW mode, LUT from OTP
	b.Command(resolutionSetting)
	b.Data(byte(c.width>>8), byte(c.width), byte(c.height>>8), byte(c.height))
	b.Command(dualSPI)
	b.Data(0x00)
	b.Command(vcomAndDataIntervalSetting)
	b.Data(0x10, 0x07) // NEW RAM: 1 = black
	b.Command(tconSetting)
	b.Data(0x22)
	return nil
}

// initPartial is EPD_7IN5_V2_Init_Part: the forced temperature selects the
// OTP partial (fast) waveform.
func (c *controller) initPartial() error {
	b := c.bus
	b.Reset()
	b.Command(panelSetting)
	b.Data(0x1F)
	b.Command(powerOn)
	if err := b.WaitIdle(); err != nil {
		return err
	}
	b.Command(cascadeSetting)
	b.Data(0x02) // use forced temperature
	b.Command(forceTemperature)
	b.Data(0x6E)
	return nil
}

// displayFull writes the whole frame to OLD RAM (inverted: 1 = white) and
// NEW RAM (1 = black) and refreshes. Keeping OLD RAM equal to the screen is
// what lets a later partial refresh drive the right transitions.
func (c *controller) displayFull(bits []byte) error {
	inv := make([]byte, len(bits))
	for i, v := range bits {
		inv[i] = ^v
	}
	c.bus.Command(dataStartTransmission1)
	c.bus.Data(inv...)
	c.bus.Command(dataStartTransmission2)
	c.bus.Data(bits...)
	return c.refresh()
}

// clear writes white to both RAMs and refreshes.
func (c *controller) clear() error {
	n := (c.width + 7) / 8 * c.height
	white := make([]byte, n)
	for i := range white {
		white[i] = 0xFF
	}
	c.bus.Command(dataStartTransmission1)
	c.bus.Data(white...)
	c.bus.Command(dataStartTransmission2)
	c.bus.Data(make([]byte, n)...)
	return c.refresh()
}

// partialWindowFor widens r to whole bytes horizontally, as the controller
// requires.
func partialWindowFor(r image.Rectangle) image.Rectangle {
	return image.Rect(r.Min.X&^7, r.Min.Y, (r.Max.X+7)&^7, r.Max.Y)
}

// displayPartial is EPD_7IN5_V2_Display_Part for region r of the full frame
// bits, followed by PARTIAL OUT. Requires partial mode (initPartial).
func (c *controller) displayPartial(bits []byte, r image.Rectangle) error {
	w := partialWindowFor(r)
	xe, ye := w.Max.X-1, w.Max.Y-1 // inclusive ends
	b := c.bus
	b.Command(vcomAndDataIntervalSetting)
	b.Data(0xA9, 0x07) // DDX inverted (NEW RAM: 1 = white), copy NEW to OLD after refresh
	b.Command(partialIn)
	b.Command(partialWindow)
	b.Data(byte(w.Min.X>>8), byte(w.Min.X), byte(xe>>8), byte(xe),
		byte(w.Min.Y>>8), byte(w.Min.Y), byte(ye>>8), byte(ye), 0x01)

	stride := (c.width + 7) / 8
	x0, x1 := w.Min.X/8, w.Max.X/8
	data := make([]byte, 0, (x1-x0)*w.Dy())
	for y := w.Min.Y; y < w.Max.Y; y++ {
		for _, v := range bits[y*stride+x0 : y*stride+x1] {
			data = append(data, ^v)
		}
	}
	b.Command(dataStartTransmission2)
	b.Data(data...)
	if err := c.refresh(); err != nil {
		return err
	}
	b.Command(partialOut)
	return nil
}

func (c *controller) refresh() error {
	c.bus.Command(displayRefresh)
	return c.bus.WaitIdle()
}

// sleep powers the panel off and enters deep sleep. Waking needs a reset
// and a full init.
func (c *controller) sleep() error {
	b := c.bus
	b.Command(vcomAndDataIntervalSetting)
	b.Data(0xF7)
	b.Command(powerOff)
	if err := b.WaitIdle(); err != nil {
		return err
	}
	b.Command(deepSleep)
	b.Data(0xA5)
	return nil
}
