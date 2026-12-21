package daemon_test

import (
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon/daemontest"
)

func TestSecondPushReplacesFirstAndFirstNeverReappears(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# First", "ttl": "10m"})
	h.Clock.Advance(time.Minute)
	second := push(t, h, map[string]any{"template": "# Second", "ttl": "2m"})

	if !sameFrame(h.Panel.Last(), second) {
		t.Fatal("second push should replace the first")
	}
	h.Clock.Advance(2 * time.Minute)
	if !isBlank(h.Panel.Last()) {
		t.Fatal("after the second push expired the baseline slot should show, not the first push")
	}
	h.Clock.Advance(10 * time.Minute)
	if !isBlank(h.Panel.Last()) || getStatus(t, h).Kind != "none" {
		t.Fatal("the first push's TTL must not bring anything back")
	}
}

func TestReplacingATTLPushWithAPermanentOneCancelsTheExpiry(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# Temporary", "ttl": "2m"})
	h.Clock.Advance(time.Minute)
	permanent := push(t, h, map[string]any{"template": "# Permanent"})

	h.Clock.Advance(time.Hour)

	if !sameFrame(h.Panel.Last(), permanent) || getStatus(t, h).Kind != "push" {
		t.Fatal("the permanent push should stay after the earlier TTL passes")
	}
}

func TestPushesInsideTheMinimumIntervalAreCoalescedToTheLatest(t *testing.T) {
	h := daemontest.New(t)
	first := push(t, h, map[string]any{"template": "# One"})
	h.Clock.Advance(5 * time.Second)
	push(t, h, map[string]any{"template": "# Two"})
	h.Clock.Advance(5 * time.Second)
	third := push(t, h, map[string]any{"template": "# Three", "title": "three"})

	if n := len(h.Panel.Writes()); n != 1 || !sameFrame(h.Panel.Last(), first) {
		t.Fatalf("panel writes = %d inside the minimum interval, want only the first", n)
	}
	if st := getStatus(t, h); st.Title != "three" {
		t.Fatalf("status should already describe the latest push, got %+v", st)
	}

	h.Clock.Advance(20 * time.Second) // 30s after the first write

	writes := h.Panel.Writes()
	if len(writes) != 2 || !sameFrame(writes[1].Frame, third) {
		t.Fatalf("panel writes = %d, want 2 with the latest push last", len(writes))
	}
	h.Clock.Advance(time.Hour)
	if n := len(h.Panel.Writes()); n != 2 {
		t.Fatalf("panel writes = %d after the queue drained, want 2", n)
	}
}

func TestPushAfterTheMinimumIntervalIsWrittenImmediately(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# One"})
	h.Clock.Advance(30 * time.Second)
	second := push(t, h, map[string]any{"template": "# Two"})

	if n := len(h.Panel.Writes()); n != 2 || !sameFrame(h.Panel.Last(), second) {
		t.Fatalf("panel writes = %d, want the second push written at once", n)
	}
}

func TestMinimumIntervalIsConfigurable(t *testing.T) {
	h := daemontest.New(t, daemontest.WithMinInterval(5*time.Second))
	push(t, h, map[string]any{"template": "# One"})
	h.Clock.Advance(5 * time.Second)
	push(t, h, map[string]any{"template": "# Two"})

	if n := len(h.Panel.Writes()); n != 2 {
		t.Fatalf("panel writes = %d, want 2 with a 5s minimum interval", n)
	}
}
