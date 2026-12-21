package daemon_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/mark3labs/mcp-go/mcp"
)

func toolText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	for _, c := range res.Content {
		if tc, ok := c.(mcp.TextContent); ok {
			return tc.Text
		}
	}
	t.Fatalf("no text content in %+v", res.Content)
	return ""
}

func TestMCPProviderLifecycle(t *testing.T) {
	up := newUpstream(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		if r.Header.Get("X-Token") != "mcp-secret" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"greeting": "hello"}`)
	})
	h := daemontest.New(t)
	c := h.MCP(t)

	res := daemontest.CallTool(t, c, "set_provider", map[string]any{
		"name":    "greet",
		"type":    "http_json",
		"config":  map[string]any{"url": up.URL, "headers": map[string]any{"X-Token": "${secrets.token}"}},
		"secrets": map[string]any{"token": "mcp-secret"},
	})
	if res.IsError || strings.Contains(toolText(t, res), "mcp-secret") {
		t.Fatalf("set_provider = %s", toolText(t, res))
	}

	res = daemontest.CallTool(t, c, "get_provider_data", map[string]any{"name": "greet"})
	var d providerDataBody
	if err := json.Unmarshal([]byte(toolText(t, res)), &d); err != nil || d.Data["greeting"] != "hello" {
		t.Fatalf("get_provider_data = %s", toolText(t, res))
	}

	if res := daemontest.CallTool(t, c, "delete_provider", map[string]any{"name": "greet"}); res.IsError {
		t.Fatalf("delete_provider = %s", toolText(t, res))
	}
	if res := daemontest.CallTool(t, c, "get_provider_data", map[string]any{"name": "greet"}); !res.IsError {
		t.Fatal("get_provider_data after delete should be a tool error")
	}
}
