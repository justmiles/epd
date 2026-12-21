package daemon_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/justmiles/epd/lib/panel"
)

func TestMCPBaselineLifecycle(t *testing.T) {
	h := daemontest.New(t)
	c := h.MCP(t)

	prev := daemontest.CallTool(t, c, "render_preview", map[string]any{"template": "# {{ .time.timezone }}"})
	if prev.IsError || !sameFrame(panel.FromImage(decodePNG(t, imageContent(t, prev)), 800, 480), literalFrame(t, "# UTC")) {
		t.Fatalf("render_preview: %+v", prev.Content)
	}
	var report struct {
		OverflowPx int      `json:"overflow_px"`
		Warnings   []string `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(textContent(prev)), &report); err != nil || report.Warnings == nil {
		t.Fatalf("render_preview text = %q (%v), want a JSON report", textContent(prev), err)
	}
	if len(h.Panel.Writes()) != 0 {
		t.Fatal("render_preview touched the panel")
	}

	if res := daemontest.CallTool(t, c, "save_baseline", map[string]any{"name": "focus", "template": "# Focus"}); res.IsError {
		t.Fatalf("save_baseline: %+v", res.Content)
	}
	if res := daemontest.CallTool(t, c, "activate_baseline", map[string]any{"name": "focus"}); res.IsError {
		t.Fatalf("activate_baseline: %+v", res.Content)
	}
	if !sameFrame(h.Panel.Last(), literalFrame(t, "# Focus")) {
		t.Fatal("activate_baseline did not show the baseline")
	}

	list := daemontest.CallTool(t, c, "list_baselines", nil)
	var lb baselinesBody
	if err := json.Unmarshal([]byte(textContent(list)), &lb); err != nil || lb.Active != "focus" || len(lb.Baselines) != 1 {
		t.Fatalf("list_baselines = %q (%v)", textContent(list), err)
	}

	if res := daemontest.CallTool(t, c, "delete_baseline", map[string]any{"name": "focus"}); res.IsError {
		t.Fatalf("delete_baseline: %+v", res.Content)
	}
	if n := len(listBaselines(t, h).Baselines); n != 0 {
		t.Fatalf("baselines after delete = %d", n)
	}
}

func TestMCPSaveBaselineTemplateErrorIsAToolErrorWithTheLine(t *testing.T) {
	h := daemontest.New(t)

	res := daemontest.CallTool(t, h.MCP(t), "save_baseline", map[string]any{"name": "x", "template": "ok\n{{ end }}"})

	if !res.IsError || !strings.Contains(textContent(res), ":2:") {
		t.Fatalf("result = %+v, want a tool error naming line 2", res.Content)
	}
}

func TestMCPActivateUnknownBaselineIsAToolError(t *testing.T) {
	h := daemontest.New(t)
	res := daemontest.CallTool(t, h.MCP(t), "activate_baseline", map[string]any{"name": "nope"})
	if !res.IsError || !strings.Contains(textContent(res), "list_baselines") {
		t.Fatalf("result = %+v", res.Content)
	}
}
