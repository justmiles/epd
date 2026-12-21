package daemon_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/justmiles/epd/lib/panel"
	"github.com/mark3labs/mcp-go/mcp"
)

type settingsBody struct {
	Timezone       string `json:"timezone"`
	RenderInterval string `json:"render_interval"`
	MinInterval    string `json:"min_interval"`
	DefaultTTL     string `json:"default_ttl"`
	Error          string `json:"error"`
}

func getSettings(t *testing.T, h *daemontest.Harness) settingsBody {
	t.Helper()
	resp := h.REST(t, http.MethodGet, "/api/v1/settings", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get settings: status %d, body %s", resp.StatusCode, resp.Body)
	}
	var out settingsBody
	resp.JSON(t, &out)
	return out
}

func setSettings(t *testing.T, h *daemontest.Harness, body map[string]any) (*daemontest.Response, settingsBody) {
	t.Helper()
	resp := h.REST(t, http.MethodPatch, "/api/v1/settings", body)
	var out settingsBody
	resp.JSON(t, &out)
	return resp, out
}

func mustSetSettings(t *testing.T, h *daemontest.Harness, body map[string]any) settingsBody {
	t.Helper()
	resp, out := setSettings(t, h, body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set settings: status %d, body %s", resp.StatusCode, resp.Body)
	}
	return out
}

func TestSettingsDefaultToTheServerOptions(t *testing.T) {
	h := daemontest.New(t)

	got := getSettings(t, h)

	if got.Timezone != "UTC" || got.RenderInterval != "15m0s" || got.MinInterval != "30s" {
		t.Fatalf("settings = %+v, want UTC, 15m0s, 30s", got)
	}
}

func TestSetSettingsChangesOnlyTheGivenFields(t *testing.T) {
	h := daemontest.New(t)

	got := mustSetSettings(t, h, map[string]any{"render_interval": "5m", "min_interval": 10})

	if got.Timezone != "UTC" || got.RenderInterval != "5m0s" || got.MinInterval != "10s" {
		t.Fatalf("settings = %+v", got)
	}
	if again := getSettings(t, h); again != got {
		t.Fatalf("get settings = %+v, want %+v", again, got)
	}
}

func TestSetSettingsRejectsBadValues(t *testing.T) {
	h := daemontest.New(t)

	for name, body := range map[string]map[string]any{
		"timezone":        {"timezone": "Mars/Olympus_Mons"},
		"render interval": {"render_interval": "soon"},
		"too short":       {"render_interval": "1s"},
		"negative":        {"min_interval": -5},
	} {
		if resp, out := setSettings(t, h, body); resp.StatusCode != http.StatusBadRequest || out.Error == "" {
			t.Errorf("%s: status %d, body %s; want 400", name, resp.StatusCode, resp.Body)
		}
	}
	if got := getSettings(t, h); got.Timezone != "UTC" || got.RenderInterval != "15m0s" || got.MinInterval != "30s" {
		t.Fatalf("a rejected update took effect: %+v", got)
	}
}

func TestTimezoneSettingChangesScheduleEvaluationAndRenderedTimes(t *testing.T) {
	h := daemontest.New(t, daemontest.WithMinInterval(time.Second))
	mustSaveBaseline(t, h, "focus", "# Focus")
	mustSaveBaseline(t, h, "away", `# Away {{ .time.now.Format "15:04 MST" }} {{ .time.timezone }}`)
	mustSetSchedule(t, h, map[string]any{
		"rules":   []map[string]any{{"baseline": "focus", "days": weekdays, "start": "10:00", "end": "18:00"}},
		"default": "away",
	})
	if got := activeBaseline(t, h); got != "focus" {
		t.Fatalf("15:04 UTC: active = %q, want focus", got)
	}
	h.Clock.Advance(time.Second)

	// 15:04:06 UTC is 09:04 in Chicago: before working hours.
	mustSetSettings(t, h, map[string]any{"timezone": "America/Chicago"})

	if got := activeBaseline(t, h); got != "away" {
		t.Fatalf("09:04 Chicago: active = %q, want away", got)
	}
	if !sameFrame(h.Panel.Last(), literalFrame(t, "# Away 09:04 CST America/Chicago")) {
		t.Fatal("panel does not show away in Chicago time")
	}
	if s := getStatus(t, h).Schedule; s == nil || s.NextChange == nil ||
		!s.NextChange.Equal(time.Date(2026, 1, 2, 16, 0, 0, 0, time.UTC)) {
		t.Fatalf("schedule = %+v, want next change at 10:00 Chicago (16:00 UTC)", s)
	}
	advanceTo(t, h, time.Date(2026, 1, 2, 16, 0, 0, 0, time.UTC))
	if got := activeBaseline(t, h); got != "focus" {
		t.Fatalf("10:00 Chicago: active = %q, want focus", got)
	}
}

func TestRenderIntervalSettingChangesTheReRenderTick(t *testing.T) {
	h := daemontest.New(t, daemontest.WithMinInterval(time.Second))
	mustSaveBaseline(t, h, "clock", `# {{ .time.now.Format "15:04" }}`)
	mustActivate(t, h, "clock")
	mustSetSettings(t, h, map[string]any{"render_interval": "1m"})

	h.Clock.Advance(time.Minute)

	if !sameFrame(h.Panel.Last(), literalFrame(t, "# 15:05")) {
		t.Fatal("the baseline was not re-rendered after the new 1m interval")
	}
}

func TestMinIntervalSettingChangesCoalescing(t *testing.T) {
	h := daemontest.New(t, daemontest.WithMinInterval(time.Hour))
	mustSetSettings(t, h, map[string]any{"min_interval": "1s"})
	push(t, h, map[string]any{"template": "# One"})
	h.Clock.Advance(time.Second)

	two := push(t, h, map[string]any{"template": "# Two"})

	if !sameFrame(h.Panel.Last(), two) {
		t.Fatal("second push was held back by the old minimum interval")
	}
}

func TestRefreshTuningIsASetting(t *testing.T) {
	h := daemontest.New(t)
	resp := h.REST(t, http.MethodGet, "/api/v1/settings", nil)
	if !contains(string(resp.Body), `"refresh":{"partial_max_area":0.3,"full_every":10,"full_max_age":"4h0m0s"}`) {
		t.Fatalf("settings = %s, want the default refresh tuning", resp.Body)
	}

	resp = h.REST(t, http.MethodPatch, "/api/v1/settings", map[string]any{"refresh": map[string]any{"full_every": 1}})
	if resp.StatusCode != http.StatusOK ||
		!contains(string(resp.Body), `"refresh":{"partial_max_area":0.3,"full_every":1,"full_max_age":"4h0m0s"}`) {
		t.Fatalf("set refresh: status %d, body %s", resp.StatusCode, resp.Body)
	}
	push(t, h, map[string]any{"template": "# Build 41"})
	h.Clock.Advance(gap)
	push(t, h, map[string]any{"template": "# Build 42"})
	h.Clock.Advance(gap)
	push(t, h, map[string]any{"template": "# Build 43"})

	if w := h.Panel.Writes(); len(w) != 3 || w[1].Mode != panel.Partial || w[2].Mode != panel.Full {
		t.Fatalf("modes = %v, want full, partial, full with full_every=1", modes(w))
	}
	for _, bad := range []map[string]any{
		{"partial_max_area": 1.5}, {"full_every": 0}, {"full_max_age": "1s"},
	} {
		if resp := h.REST(t, http.MethodPatch, "/api/v1/settings", map[string]any{"refresh": bad}); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("refresh %v: status %d, want 400", bad, resp.StatusCode)
		}
	}
}

func TestSettingsPersistAndOptionsOnlySeedThem(t *testing.T) {
	chicago, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}
	h := daemontest.New(t, daemontest.WithLocation(chicago))
	if got := getSettings(t, h).Timezone; got != "America/Chicago" {
		t.Fatalf("seeded timezone = %q", got)
	}
	mustSetSettings(t, h, map[string]any{"timezone": "Europe/Paris", "render_interval": "2m"})
	h.Server.Close()

	h2 := daemontest.New(t, daemontest.WithStateDir(h.StateDir), daemontest.WithClock(h.Clock),
		daemontest.WithLocation(chicago), daemontest.WithRenderInterval(time.Hour))

	if got := getSettings(t, h2); got.Timezone != "Europe/Paris" || got.RenderInterval != "2m0s" || got.MinInterval != "30s" {
		t.Fatalf("after restart: settings = %+v, want the persisted values", got)
	}
}

func TestMCPSettingsAndSchedule(t *testing.T) {
	h := daemontest.New(t)
	mustSaveBaseline(t, h, "focus", "# Focus")
	mustSaveBaseline(t, h, "away", "# Away")
	c := h.MCP(t)

	res := daemontest.CallTool(t, c, "set_settings", map[string]any{"timezone": "Asia/Tokyo"})
	if res.IsError || !contains(textContent(res), "Asia/Tokyo") {
		t.Fatalf("set_settings: %s", textContent(res))
	}
	res = daemontest.CallTool(t, c, "get_settings", nil)
	if res.IsError || !contains(textContent(res), "Asia/Tokyo") {
		t.Fatalf("get_settings: %s", textContent(res))
	}

	// 15:04 UTC is 00:04 Saturday in Tokyo.
	res = daemontest.CallTool(t, c, "set_schedule", map[string]any{
		"rules":   []any{map[string]any{"baseline": "focus", "days": []any{"sat", "sun"}, "start": "00:00", "end": "24:00"}},
		"default": "away",
	})
	if res.IsError {
		t.Fatalf("set_schedule: %s", textContent(res))
	}
	if got := activeBaseline(t, h); got != "focus" {
		t.Fatalf("active = %q, want focus", got)
	}
	res = daemontest.CallTool(t, c, "get_schedule", nil)
	if res.IsError || !contains(textContent(res), `"default":"away"`) {
		t.Fatalf("get_schedule: %s", textContent(res))
	}
	req := mcp.CallToolRequest{}
	req.Params.Name = "set_schedule"
	req.Params.Arguments = map[string]any{"rules": []any{map[string]any{"baseline": "nope", "start": "00:00", "end": "24:00"}}}
	if res, err := c.CallTool(context.Background(), req); err == nil && !res.IsError {
		t.Fatalf("set_schedule with an unknown baseline succeeded: %s", textContent(res))
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
