package panel_test

import (
	"image"
	"testing"

	"github.com/justmiles/epd/lib/panel"
)

func TestFakeReportsConfiguredDimensions(t *testing.T) {
	var p panel.Panel = panel.NewFake(64, 32)

	if p.Width() != 64 || p.Height() != 32 {
		t.Fatalf("dimensions = %dx%d, want 64x32", p.Width(), p.Height())
	}
}

func TestFakeRecordsFullRefreshesAndClears(t *testing.T) {
	fake := panel.NewFake(8, 1)
	f := panel.NewFrame(8, 1)
	f.Bits[0] = 0xF0

	if err := fake.Refresh(f); err != nil {
		t.Fatal(err)
	}
	f.Bits[0] = 0x00 // caller mutating its frame must not alter the record
	if err := fake.Clear(); err != nil {
		t.Fatal(err)
	}

	got := fake.Writes()
	if len(got) != 2 {
		t.Fatalf("recorded %d writes, want 2", len(got))
	}
	if got[0].Mode != panel.Full || got[0].Frame.Bits[0] != 0xF0 {
		t.Fatalf("write 0 = %v %X, want full F0", got[0].Mode, got[0].Frame.Bits)
	}
	if got[1].Mode != panel.Full || got[1].Frame.Bits[0] != 0x00 {
		t.Fatalf("clear should record a full white frame, got %v %X", got[1].Mode, got[1].Frame.Bits)
	}
	if last := fake.Last(); last == nil || last.Bits[0] != 0x00 {
		t.Fatalf("Last() = %v, want the cleared frame", last)
	}
}

func TestFakeRejectsFramesOfTheWrongSize(t *testing.T) {
	fake := panel.NewFake(8, 1)

	if err := fake.Refresh(panel.NewFrame(16, 1)); err == nil {
		t.Fatal("expected error for mismatched frame size")
	}
	if len(fake.Writes()) != 0 {
		t.Fatal("rejected frame should not be recorded")
	}
}

func TestFakeTracksSleepAndInit(t *testing.T) {
	fake := panel.NewFake(8, 1)

	_ = fake.Init()
	_ = fake.Sleep()
	if !fake.Asleep() {
		t.Fatal("expected asleep after Sleep")
	}
	_ = fake.Init()
	if fake.Asleep() {
		t.Fatal("expected awake after Init")
	}
}

func TestFakeRecordsPartialRefreshesWithTheirRegion(t *testing.T) {
	fake := panel.NewFake(16, 4)
	f := panel.NewFrame(16, 4)
	f.Bits[2] = 0x80 // pixel (0,1)
	region := image.Rect(0, 1, 8, 2)

	if err := fake.RefreshPartial(f, region); err != nil {
		t.Fatal(err)
	}

	got := fake.Writes()
	if len(got) != 1 || got[0].Mode != panel.Partial || got[0].Region != region {
		t.Fatalf("writes = %+v, want one partial of %v", got, region)
	}
	if !got[0].Frame.Black(0, 1) {
		t.Fatal("partial write should record the whole new frame")
	}
	if panel.Partial.String() != "partial" {
		t.Fatalf("Partial.String() = %q", panel.Partial.String())
	}
}

func TestFakeRejectsPartialRegionsOutsideThePanel(t *testing.T) {
	fake := panel.NewFake(16, 4)

	for _, r := range []image.Rectangle{image.Rect(0, 0, 17, 1), image.Rect(0, 0, 0, 0)} {
		if err := fake.RefreshPartial(panel.NewFrame(16, 4), r); err == nil {
			t.Fatalf("expected error for region %v", r)
		}
	}
	if len(fake.Writes()) != 0 {
		t.Fatal("rejected partial should not be recorded")
	}
}
