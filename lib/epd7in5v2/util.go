package epd7in5v2

import (
	"errors"
	"time"

	rpio "github.com/stianeikeland/go-rpio/v4"
)

// busyTimeout bounds how long WaitIdle waits for the controller. A full
// refresh takes a few seconds.
const busyTimeout = 60 * time.Second

// rpiBus is the bus over Raspberry Pi GPIO and SPI0 (via /dev/gpiomem).
type rpiBus struct {
	rst, dc, cs, busy rpio.Pin
}

func newRPIBus(rst, dc, cs, busy uint8) (*rpiBus, error) {
	if err := rpio.Open(); err != nil {
		return nil, err
	}
	b := &rpiBus{rst: rpio.Pin(rst), dc: rpio.Pin(dc), cs: rpio.Pin(cs), busy: rpio.Pin(busy)}
	b.rst.Output()
	b.dc.Output()
	b.cs.Output()
	b.busy.Input()
	rpio.SpiChipSelect(0)
	return b, nil
}

// Reset is the reference reset pulse: high 20ms, low 2ms, high 20ms.
func (b *rpiBus) Reset() {
	b.rst.High()
	time.Sleep(20 * time.Millisecond)
	b.rst.Low()
	time.Sleep(2 * time.Millisecond)
	b.rst.High()
	time.Sleep(20 * time.Millisecond)
}

func (b *rpiBus) Command(c byte) {
	b.dc.Low()
	b.write([]byte{c})
}

func (b *rpiBus) Data(d ...byte) {
	b.dc.High()
	b.write(d)
}

// write sends p in one SPI transaction (a whole frame at once rather than a
// transaction per byte).
func (b *rpiBus) write(p []byte) {
	b.cs.Low()
	if err := rpio.SpiBegin(rpio.Spi0); err != nil {
		panic(err) // the SPI registers are not mapped: unrecoverable
	}
	rpio.SpiTransmit(p...)
	rpio.SpiEnd(rpio.Spi0)
	b.cs.High()
}

// WaitIdle waits (after the reference's minimum 100ms settle) until BUSY
// goes high, polling GET STATUS as the Python reference does.
func (b *rpiBus) WaitIdle() error {
	time.Sleep(100 * time.Millisecond)
	deadline := time.Now().Add(busyTimeout)
	for {
		b.Command(getStatus)
		if b.busy.Read() == rpio.High {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("epd7in5v2: timed out waiting for BUSY; is the panel connected and initialized?")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
