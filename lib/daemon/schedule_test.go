package daemon_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon/daemontest"
)

// weekdays is Monday to Friday in rule form.
var weekdays = []string{"mon", "tue", "wed", "thu", "fri"}

func setSchedule(t *testing.T, h *daemontest.Harness, body map[string]any) *daemontest.Response {
	t.Helper()
	return h.REST(t, http.MethodPut, "/api/v1/schedule", body)
}

func mustSetSchedule(t *testing.T, h *daemontest.Harness, body map[string]any) {
	t.Helper()
	if resp := setSchedule(t, h, body); resp.StatusCode != http.StatusOK {
		t.Fatalf("set schedule: status %d, body %s", resp.StatusCode, resp.Body)
	}
}

// advanceTo moves the fake clock forward to at.
func advanceTo(t *testing.T, h *daemontest.Harness, at time.Time) {
	t.Helper()
	d := at.Sub(h.Clock.Now())
	if d < 0 {
		t.Fatalf("advanceTo %v: clock is already at %v", at, h.Clock.Now())
	}
	h.Clock.Advance(d)
}

func activeBaseline(t *testing.T, h *daemontest.Harness) string {
	t.Helper()
	st := getStatus(t, h)
	if st.Baseline == nil {
		return ""
	}
	return st.Baseline.Name
}

// workdaySchedule saves focus/away and schedules focus on weekdays 09:00-17:00.
func workdaySchedule(t *testing.T, h *daemontest.Harness) {
	t.Helper()
	mustSaveBaseline(t, h, "focus", "# Focus")
	mustSaveBaseline(t, h, "away", "# Away")
	mustSetSchedule(t, h, map[string]any{
		"rules":   []map[string]any{{"baseline": "focus", "days": weekdays, "start": "09:00", "end": "17:00"}},
		"default": "away",
	})
}

// Epoch is Friday 2026-01-02 15:04:05 UTC.
var (
	friday1700 = time.Date(2026, 1, 2, 17, 0, 0, 0, time.UTC)
	monday0900 = time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	monday1700 = time.Date(2026, 1, 5, 17, 0, 0, 0, time.UTC)
)

func TestScheduleSwitchesBaselinesAtRuleBoundaries(t *testing.T) {
	h := daemontest.New(t, daemontest.WithMinInterval(time.Second))
	workdaySchedule(t, h)

	if got := activeBaseline(t, h); got != "focus" {
		t.Fatalf("Friday 15:04: active = %q, want focus", got)
	}
	if !sameFrame(h.Panel.Last(), literalFrame(t, "# Focus")) {
		t.Fatal("panel does not show focus")
	}

	advanceTo(t, h, friday1700.Add(-time.Second))
	if got := activeBaseline(t, h); got != "focus" {
		t.Fatalf("Friday 16:59:59: active = %q, want focus", got)
	}
	advanceTo(t, h, friday1700)
	if got := activeBaseline(t, h); got != "away" {
		t.Fatalf("Friday 17:00: active = %q, want away", got)
	}
	if !sameFrame(h.Panel.Last(), literalFrame(t, "# Away")) {
		t.Fatal("panel does not show away")
	}

	advanceTo(t, h, monday0900.Add(-time.Second))
	if got := activeBaseline(t, h); got != "away" {
		t.Fatalf("weekend: active = %q, want away", got)
	}
	advanceTo(t, h, monday0900)
	if got := activeBaseline(t, h); got != "focus" {
		t.Fatalf("Monday 09:00: active = %q, want focus", got)
	}
	advanceTo(t, h, monday1700)
	if got := activeBaseline(t, h); got != "away" {
		t.Fatalf("Monday 17:00: active = %q, want away", got)
	}
}

func TestFirstMatchingRuleWinsWhenRulesOverlap(t *testing.T) {
	h := daemontest.New(t, daemontest.WithMinInterval(time.Second))
	mustSaveBaseline(t, h, "standup", "# Standup")
	mustSaveBaseline(t, h, "focus", "# Focus")
	mustSaveBaseline(t, h, "away", "# Away")
	mustSetSchedule(t, h, map[string]any{
		"rules": []map[string]any{
			{"baseline": "standup", "days": weekdays, "start": "15:00", "end": "15:30"},
			{"baseline": "focus", "days": weekdays, "start": "09:00", "end": "17:00"},
		},
		"default": "away",
	})

	if got := activeBaseline(t, h); got != "standup" {
		t.Fatalf("15:04: active = %q, want standup (the first match)", got)
	}
	if st := getStatus(t, h); st.Schedule == nil || st.Schedule.CurrentRule == nil || *st.Schedule.CurrentRule != 0 {
		t.Fatalf("schedule status = %+v, want current_rule 0", st.Schedule)
	}
	advanceTo(t, h, time.Date(2026, 1, 2, 15, 30, 0, 0, time.UTC))
	if got := activeBaseline(t, h); got != "focus" {
		t.Fatalf("15:30: active = %q, want focus", got)
	}
}

func TestScheduleReferencingUnknownBaselinesIsRejected(t *testing.T) {
	h := daemontest.New(t)
	mustSaveBaseline(t, h, "focus", "# Focus")

	for name, body := range map[string]map[string]any{
		"rule":     {"rules": []map[string]any{{"baseline": "nope", "start": "09:00", "end": "17:00"}}, "default": "focus"},
		"default":  {"rules": []map[string]any{{"baseline": "focus", "start": "09:00", "end": "17:00"}}, "default": "nope"},
		"bad time": {"rules": []map[string]any{{"baseline": "focus", "start": "9am", "end": "17:00"}}},
		"bad day":  {"rules": []map[string]any{{"baseline": "focus", "days": []string{"funday"}, "start": "09:00", "end": "17:00"}}},
	} {
		resp := setSchedule(t, h, body)
		var out struct {
			Error string `json:"error"`
		}
		resp.JSON(t, &out)
		if resp.StatusCode != http.StatusBadRequest || out.Error == "" {
			t.Errorf("%s: status %d, body %s; want 400 with an error", name, resp.StatusCode, resp.Body)
		}
	}
	if st := getStatus(t, h); st.Schedule != nil || st.Baseline != nil {
		t.Fatalf("a rejected schedule took effect: %+v", st)
	}
}

func TestManualActivationHoldsUntilTheNextBoundary(t *testing.T) {
	h := daemontest.New(t, daemontest.WithMinInterval(time.Second))
	workdaySchedule(t, h)
	mustSaveBaseline(t, h, "party", "# Party")
	h.Clock.Advance(time.Minute)

	mustActivate(t, h, "party")

	st := getStatus(t, h)
	if s := st.Schedule; s == nil || !s.ManualHold || s.HoldUntil == nil || !s.HoldUntil.Equal(friday1700) ||
		s.Baseline != "focus" {
		t.Fatalf("schedule status = %+v, want a manual hold until Friday 17:00 with focus scheduled", st.Schedule)
	}
	h.Clock.Advance(30 * time.Minute) // re-render ticks and such must not undo the hold
	if got := activeBaseline(t, h); got != "party" {
		t.Fatalf("during the hold: active = %q, want party", got)
	}

	advanceTo(t, h, friday1700)

	if got := activeBaseline(t, h); got != "away" {
		t.Fatalf("after the boundary: active = %q, want away", got)
	}
	if s := getStatus(t, h).Schedule; s.ManualHold || s.HoldUntil != nil {
		t.Fatalf("schedule status = %+v, want the hold ended", s)
	}
	advanceTo(t, h, monday0900)
	if got := activeBaseline(t, h); got != "focus" {
		t.Fatalf("Monday 09:00: active = %q, want focus", got)
	}
}

func TestDeletingAScheduledBaselineIsRejected(t *testing.T) {
	h := daemontest.New(t)
	workdaySchedule(t, h)

	if resp := h.REST(t, http.MethodDelete, "/api/v1/baselines/away", nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d, body %s; want 400", resp.StatusCode, resp.Body)
	}
	if n := len(listBaselines(t, h).Baselines); n != 2 {
		t.Fatalf("baselines = %d, want 2", n)
	}
}

func TestScheduleAndManualHoldSurviveARestart(t *testing.T) {
	h := daemontest.New(t, daemontest.WithMinInterval(time.Second))
	workdaySchedule(t, h)
	mustSaveBaseline(t, h, "party", "# Party")
	mustActivate(t, h, "party")
	h.Server.Close()

	h2 := daemontest.New(t, daemontest.WithStateDir(h.StateDir), daemontest.WithClock(h.Clock),
		daemontest.WithMinInterval(time.Second))

	if s := getStatus(t, h2).Schedule; s == nil || !s.ManualHold || activeBaseline(t, h2) != "party" {
		t.Fatalf("after restart: schedule %+v, active %q; want party held", s, activeBaseline(t, h2))
	}
	advanceTo(t, h2, friday1700)
	if got := activeBaseline(t, h2); got != "away" {
		t.Fatalf("after the boundary: active = %q, want away", got)
	}
}

func TestRestartAfterABoundaryPassedAppliesTheSchedule(t *testing.T) {
	h := daemontest.New(t, daemontest.WithMinInterval(time.Second))
	workdaySchedule(t, h)
	mustSaveBaseline(t, h, "party", "# Party")
	mustActivate(t, h, "party")
	h.Server.Close()
	advanceTo(t, h, monday0900.Add(time.Hour)) // down over the weekend

	h2 := daemontest.New(t, daemontest.WithStateDir(h.StateDir), daemontest.WithClock(h.Clock),
		daemontest.WithMinInterval(time.Second))

	if got := activeBaseline(t, h2); got != "focus" {
		t.Fatalf("active = %q, want focus", got)
	}
	if !sameFrame(h2.Panel.Last(), literalFrame(t, "# Focus")) {
		t.Fatal("panel does not show focus")
	}
}

func TestScheduledSwitchDoesNotDropAPush(t *testing.T) {
	h := daemontest.New(t, daemontest.WithMinInterval(time.Second))
	workdaySchedule(t, h)
	h.Clock.Advance(time.Second)
	pushed := push(t, h, map[string]any{"template": "# Deploy running"})

	advanceTo(t, h, friday1700)

	if st := getStatus(t, h); st.Kind != "push" || activeBaseline(t, h) != "away" {
		t.Fatalf("status = %+v, want the push still showing with away active", st)
	}
	if !sameFrame(h.Panel.Last(), pushed) {
		t.Fatal("the push left the panel")
	}
}
