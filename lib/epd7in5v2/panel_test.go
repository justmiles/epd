package epd7in5v2

import (
	"bytes"
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/justmiles/epd/lib/panel"
)

// fakeBus records the controller traffic as one op per command (with the
// data bytes that follow it), plus "reset" and "wait" markers.
type fakeBus struct{ ops []op }

type op struct {
	name string // "reset", "wait", or "cmd"
	cmd  byte
	data []byte
}

func (b *fakeBus) Reset()          { b.ops = append(b.ops, op{name: "reset"}) }
func (b *fakeBus) Command(c byte)  { b.ops = append(b.ops, op{name: "cmd", cmd: c}) }
func (b *fakeBus) WaitIdle() error { b.ops = append(b.ops, op{name: "wait"}); return nil }
func (b *fakeBus) Data(d ...byte) {
	last := &b.ops[len(b.ops)-1]
	last.data = append(last.data, d...)
}

// trace renders ops compactly: "reset", "wait", "12", "50:A9 07".
func (b *fakeBus) trace() []string {
	var out []string
	for _, o := range b.ops {
		switch {
		case o.name != "cmd":
			out = append(out, o.name)
		case len(o.data) == 0:
			out = append(out, fmt.Sprintf("%02X", o.cmd))
		default:
			out = append(out, fmt.Sprintf("%02X:% X", o.cmd, o.data))
		}
	}
	return out
}

func (b *fakeBus) take() []string { t := b.trace(); b.ops = nil; return t }

func (b *fakeBus) find(cmd byte) *op {
	for i := range b.ops {
		if b.ops[i].name == "cmd" && b.ops[i].cmd == cmd {
			return &b.ops[i]
		}
	}
	return nil
}

func assertTrace(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, " | ") != strings.Join(want, " | ") {
		t.Fatalf("controller traffic:\n got  %s\n want %s", strings.Join(got, " | "), strings.Join(want, " | "))
	}
}

// Waveshare EPD_7IN5_V2_Init (C reference, 2023-12) for a 16x2 panel.
var fullInit = []string{
	"reset", "01:07 07 3F 3F", "06:17 17 28 17", "04", "wait",
	"00:1F", "61:00 10 00 02", "15:00", "50:10 07", "60:22",
}

// Waveshare EPD_7IN5_V2_Init_Part.
var partialInit = []string{"reset", "00:1F", "04", "wait", "E0:02", "E5:6E"}

func newTestPanel(w, h int) (*Panel, *fakeBus) {
	b := &fakeBus{}
	return newPanel(b, w, h), b
}

func frame16x2(bits ...byte) *panel.Frame {
	f := panel.NewFrame(16, 2)
	copy(f.Bits, bits)
	return f
}

func TestInitSendsTheFullInitSequence(t *testing.T) {
	p, bus := newTestPanel(16, 2)

	if err := p.Init(); err != nil {
		t.Fatal(err)
	}

	assertTrace(t, bus.take(), fullInit...)
}

// The full refresh writes OLD RAM (0x10) as well as NEW (0x13) so a later
// partial refresh diffs against what is really on the panel.
func TestRefreshWritesOldAndNewRAMThenRefreshes(t *testing.T) {
	p, bus := newTestPanel(16, 2)
	_ = p.Init()
	bus.take()

	if err := p.Refresh(frame16x2(0xF0, 0x01, 0x00, 0xFF)); err != nil {
		t.Fatal(err)
	}

	assertTrace(t, bus.take(), "10:0F FE FF 00", "13:F0 01 00 FF", "12", "wait")
}

func TestRefreshPartialSwitchesToPartialModeAndSendsTheWindow(t *testing.T) {
	p, bus := newTestPanel(16, 2)
	_ = p.Init()
	_ = p.Refresh(frame16x2())
	bus.take()

	// One black pixel at (9,1): the window widens to bytes x 8..15, row 1.
	f := frame16x2(0x00, 0x00, 0x00, 0x40)
	if err := p.RefreshPartial(f, image.Rect(9, 1, 10, 2)); err != nil {
		t.Fatal(err)
	}

	want := append(append([]string{}, partialInit...),
		"50:A9 07", "91", "90:00 08 00 0F 00 01 00 01 01", "13:BF", "12", "wait", "92")
	assertTrace(t, bus.take(), want...)
}

func TestConsecutivePartialsInitPartialModeOnce(t *testing.T) {
	p, bus := newTestPanel(16, 2)
	_ = p.Init()
	_ = p.Refresh(frame16x2())
	_ = p.RefreshPartial(frame16x2(0x80), image.Rect(0, 0, 1, 1))
	bus.take()

	_ = p.RefreshPartial(frame16x2(0xC0), image.Rect(0, 0, 2, 1))

	assertTrace(t, bus.take(), "50:A9 07", "91", "90:00 00 00 07 00 00 00 00 01", "13:3F", "12", "wait", "92")
}

func TestRefreshAfterPartialReinitializesFullMode(t *testing.T) {
	p, bus := newTestPanel(16, 2)
	_ = p.Init()
	_ = p.Refresh(frame16x2())
	_ = p.RefreshPartial(frame16x2(0x80), image.Rect(0, 0, 1, 1))
	bus.take()

	_ = p.Refresh(frame16x2(0xAA, 0xAA, 0xAA, 0xAA))

	want := append(append([]string{}, fullInit...), "10:55 55 55 55", "13:AA AA AA AA", "12", "wait")
	assertTrace(t, bus.take(), want...)
}

// After power-up OLD RAM is unknown, so a partial before any full refresh
// would drive garbage transitions; the driver does a full refresh instead.
func TestPartialBeforeAnyFullRefreshFallsBackToFull(t *testing.T) {
	p, bus := newTestPanel(16, 2)
	_ = p.Init()
	bus.take()

	_ = p.RefreshPartial(frame16x2(0x80), image.Rect(0, 0, 1, 1))

	assertTrace(t, bus.take(), "10:7F FF FF FF", "13:80 00 00 00", "12", "wait")
}

// The C reference computes the window's low bytes as x_end%256-1, which is
// wrong when x_end is a multiple of 256; the inclusive end must be 767 here.
func TestPartialWindowIsByteAlignedWithInclusiveEnds(t *testing.T) {
	p, bus := newTestPanel(800, 480)
	_ = p.Init()
	_ = p.Refresh(panel.NewFrame(800, 480))
	bus.take()

	f := panel.NewFrame(800, 480)
	if err := p.RefreshPartial(f, image.Rect(250, 10, 765, 256)); err != nil {
		t.Fatal(err)
	}

	win := bus.find(partialWindow)
	if win == nil || !bytes.Equal(win.data, []byte{0x00, 0xF8, 0x02, 0xFF, 0x00, 0x0A, 0x00, 0xFF, 0x01}) {
		t.Fatalf("partial window = % X, want 00 F8 02 FF 00 0A 00 FF 01", win)
	}
	if data := bus.find(dataStartTransmission2); data == nil || len(data.data) != (768-248)/8*(256-10) {
		t.Fatalf("partial data length wrong")
	}
}

func TestRefreshPartialRejectsRegionsOutsideThePanel(t *testing.T) {
	p, _ := newTestPanel(16, 2)
	_ = p.Init()

	if err := p.RefreshPartial(frame16x2(), image.Rect(0, 0, 17, 1)); err == nil {
		t.Fatal("expected error")
	}
}

func TestClearWritesWhiteToBothRAMs(t *testing.T) {
	p, bus := newTestPanel(16, 2)
	_ = p.Init()
	bus.take()

	_ = p.Clear()

	assertTrace(t, bus.take(), "10:FF FF FF FF", "13:00 00 00 00", "12", "wait")
}

func TestSleepThenRefreshWakesWithAFullInit(t *testing.T) {
	p, bus := newTestPanel(16, 2)
	_ = p.Init()
	bus.take()

	_ = p.Sleep()
	assertTrace(t, bus.take(), "50:F7", "02", "wait", "07:A5")

	_ = p.Refresh(frame16x2())
	want := append(append([]string{}, fullInit...), "10:FF FF FF FF", "13:00 00 00 00", "12", "wait")
	assertTrace(t, bus.take(), want...)
}
