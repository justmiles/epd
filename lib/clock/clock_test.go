package clock_test

import (
	"testing"
	"time"

	"github.com/justmiles/epd/lib/clock"
)

var t0 = time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)

func fired(c <-chan time.Time) (time.Time, bool) {
	select {
	case v := <-c:
		return v, true
	default:
		return time.Time{}, false
	}
}

func TestFakeNowAdvances(t *testing.T) {
	c := clock.NewFake(t0)

	c.Advance(90 * time.Second)

	if got := c.Now(); !got.Equal(t0.Add(90 * time.Second)) {
		t.Fatalf("Now() = %v, want %v", got, t0.Add(90*time.Second))
	}
}

func TestFakeTimerFiresOnlyWhenDue(t *testing.T) {
	c := clock.NewFake(t0)
	timer := c.NewTimer(time.Minute)

	c.Advance(59 * time.Second)
	if _, ok := fired(timer.C()); ok {
		t.Fatal("timer fired early")
	}

	c.Advance(time.Second)
	v, ok := fired(timer.C())
	if !ok || !v.Equal(t0.Add(time.Minute)) {
		t.Fatalf("timer fired=%v at %v, want fired at %v", ok, v, t0.Add(time.Minute))
	}

	c.Advance(time.Hour)
	if _, ok := fired(timer.C()); ok {
		t.Fatal("one-shot timer fired twice")
	}
}

func TestFakeTimerStopAndReset(t *testing.T) {
	c := clock.NewFake(t0)
	timer := c.NewTimer(time.Minute)

	if !timer.Stop() {
		t.Fatal("Stop on pending timer should report true")
	}
	c.Advance(2 * time.Minute)
	if _, ok := fired(timer.C()); ok {
		t.Fatal("stopped timer fired")
	}

	timer.Reset(10 * time.Second)
	c.Advance(10 * time.Second)
	if v, ok := fired(timer.C()); !ok || !v.Equal(t0.Add(130*time.Second)) {
		t.Fatalf("reset timer fired=%v at %v", ok, v)
	}
}

func TestFakeTickerFiresEachPeriodAndStops(t *testing.T) {
	c := clock.NewFake(t0)
	ticker := c.NewTicker(10 * time.Second)

	var ticks []time.Time
	for i := 0; i < 3; i++ {
		c.Advance(10 * time.Second)
		v, ok := fired(ticker.C())
		if !ok {
			t.Fatalf("tick %d missing", i)
		}
		ticks = append(ticks, v)
	}
	for i, v := range ticks {
		if want := t0.Add(time.Duration(i+1) * 10 * time.Second); !v.Equal(want) {
			t.Fatalf("tick %d at %v, want %v", i, v, want)
		}
	}

	ticker.Stop()
	c.Advance(time.Minute)
	if _, ok := fired(ticker.C()); ok {
		t.Fatal("stopped ticker fired")
	}
}

func TestFakeAfterFuncRunsCallbacksInDeadlineOrder(t *testing.T) {
	c := clock.NewFake(t0)
	var order []string
	var seenAt []time.Time
	c.AfterFunc(2*time.Minute, func() { order = append(order, "b"); seenAt = append(seenAt, c.Now()) })
	c.AfterFunc(time.Minute, func() { order = append(order, "a"); seenAt = append(seenAt, c.Now()) })
	cancelled := c.AfterFunc(90*time.Second, func() { order = append(order, "x") })
	cancelled.Stop()

	c.Advance(5 * time.Minute)

	if len(order) != 2 || order[0] != "a" || order[1] != "b" {
		t.Fatalf("order = %v, want [a b]", order)
	}
	if !seenAt[0].Equal(t0.Add(time.Minute)) || !seenAt[1].Equal(t0.Add(2*time.Minute)) {
		t.Fatalf("callbacks saw Now() = %v, want their deadlines", seenAt)
	}
	if !c.Now().Equal(t0.Add(5 * time.Minute)) {
		t.Fatalf("Now() = %v after advance", c.Now())
	}
}

func TestFakeAfterFuncCanScheduleMoreWorkWithinOneAdvance(t *testing.T) {
	c := clock.NewFake(t0)
	n := 0
	var again func()
	again = func() {
		n++
		c.AfterFunc(time.Minute, again)
	}
	c.AfterFunc(time.Minute, again)

	c.Advance(3 * time.Minute)

	if n != 3 {
		t.Fatalf("callback ran %d times, want 3", n)
	}
}

func TestRealClockSatisfiesInterface(t *testing.T) {
	var c clock.Clock = clock.Real()

	timer := c.NewTimer(time.Millisecond)
	select {
	case <-timer.C():
	case <-time.After(time.Second):
		t.Fatal("real timer did not fire")
	}
	if c.Now().IsZero() {
		t.Fatal("real Now() is zero")
	}
}
