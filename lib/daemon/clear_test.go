package daemon_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon/daemontest"
)

func TestClearBlanksThePanelAndIsReflectedInStatus(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# Something", "ttl": "5m"})
	h.Clock.Advance(time.Minute)

	resp := h.REST(t, http.MethodPost, "/api/v1/screens/clear", map[string]any{"source": "ops"})

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clear: status %d, body %s", resp.StatusCode, resp.Body)
	}
	if !isBlank(h.Panel.Last()) || len(h.Panel.Writes()) != 2 {
		t.Fatalf("panel writes = %d; clear should write one blank frame", len(h.Panel.Writes()))
	}
	st := getStatus(t, h)
	if st.Kind != "clear" || st.Source != "ops" || st.ExpiresAt != nil {
		t.Fatalf("status = %+v, want kind clear from ops with no expiry", st)
	}
	if want := daemontest.Epoch.Add(time.Minute); st.PushedAt == nil || !st.PushedAt.Equal(want) {
		t.Fatalf("pushed_at = %v, want %v", st.PushedAt, want)
	}

	h.Clock.Advance(10 * time.Minute) // past the cleared push's TTL
	if n := len(h.Panel.Writes()); n != 2 || getStatus(t, h).Kind != "clear" {
		t.Fatalf("cleared screen changed after the old TTL: writes = %d", n)
	}
}

func TestMCPShowMarkdownTakesATTL(t *testing.T) {
	h := daemontest.New(t)
	c := h.MCP(t)

	res := daemontest.CallTool(t, c, "show_markdown", map[string]any{"template": "# Brief", "ttl": "2m"})
	if res.IsError {
		t.Fatalf("show_markdown failed: %+v", res.Content)
	}
	h.Clock.Advance(2 * time.Minute)

	if !isBlank(h.Panel.Last()) || getStatus(t, h).Kind != "none" {
		t.Fatal("MCP push with ttl should expire to the baseline slot")
	}
	if res := daemontest.CallTool(t, c, "show_markdown", map[string]any{"template": "# x", "ttl": 30}); res.IsError {
		t.Fatalf("numeric ttl rejected: %+v", res.Content)
	}
}

func TestClearOverMCP(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# Something"})
	h.Clock.Advance(time.Minute)

	res := daemontest.CallTool(t, h.MCP(t), "clear", map[string]any{})

	if res.IsError {
		t.Fatalf("clear failed: %+v", res.Content)
	}
	if !isBlank(h.Panel.Last()) || getStatus(t, h).Kind != "clear" {
		t.Fatal("MCP clear should blank the panel")
	}
}
