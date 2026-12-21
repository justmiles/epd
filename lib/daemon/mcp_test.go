package daemon_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/justmiles/epd/lib/panel"
	"github.com/mark3labs/mcp-go/mcp"
)

func TestMCPListsToolsAndShowsMarkdown(t *testing.T) {
	h := daemontest.New(t)
	c := h.MCP(t)

	tools, err := c.ListTools(context.Background(), mcp.ListToolsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	if want := []string{"activate_baseline", "clear", "delete_baseline", "delete_provider", "get_display", "get_provider_data", "get_schedule", "get_settings", "get_status",
		"list_baselines", "list_history", "list_providers", "render_preview", "reshow", "save_baseline", "set_provider", "set_schedule", "set_settings",
		"show_image", "show_markdown"}; !slices.Equal(names, want) {
		t.Fatalf("tools = %v, want %v", names, want)
	}

	res := daemontest.CallTool(t, c, "show_markdown", map[string]any{"template": "# From MCP", "title": "t"})
	if res.IsError {
		t.Fatalf("show_markdown failed: %+v", res.Content)
	}
	if len(h.Panel.Writes()) != 1 {
		t.Fatalf("panel received %d writes, want 1", len(h.Panel.Writes()))
	}
	if img := imageContent(t, res); !bytes.Equal(panel.FromImage(decodePNG(t, img), 800, 480).Bits, h.Panel.Last().Bits) {
		t.Fatal("show_markdown image differs from the panel frame")
	}

	disp := daemontest.CallTool(t, c, "get_display", nil)
	if !bytes.Equal(panel.FromImage(decodePNG(t, imageContent(t, disp)), 800, 480).Bits, h.Panel.Last().Bits) {
		t.Fatal("get_display image differs from the panel frame")
	}
}

func TestMCPShowMarkdownOverflowIsAToolErrorWithPreview(t *testing.T) {
	h := daemontest.New(t)
	c := h.MCP(t)

	res := daemontest.CallTool(t, c, "show_markdown", map[string]any{"template": strings.Repeat("- line\n", 200)})

	if !res.IsError {
		t.Fatal("expected a tool error for overflowing content")
	}
	if !strings.Contains(textContent(res), "px too tall") {
		t.Fatalf("error text %q does not report the overflow", textContent(res))
	}
	if decodePNG(t, imageContent(t, res)).Bounds().Dy() <= 480 {
		t.Fatal("preview should show the content at its full natural height")
	}
	if len(h.Panel.Writes()) != 0 {
		t.Fatal("overflowing content reached the panel")
	}
}

func TestMCPGetStatusReportsPanelSize(t *testing.T) {
	h := daemontest.New(t)
	c := h.MCP(t)

	res := daemontest.CallTool(t, c, "get_status", nil)

	var st statusBody
	if err := json.Unmarshal([]byte(textContent(res)), &st); err != nil {
		t.Fatalf("get_status text is not JSON: %v", err)
	}
	if st.Kind != "none" || st.Panel.Width != 800 || st.Panel.Height != 480 {
		t.Fatalf("status = %+v", st)
	}
}

func TestMCPToolDescriptionsGuideRoutingAndAnnotateReadOnly(t *testing.T) {
	h := daemontest.New(t)
	tools, err := h.MCP(t).ListTools(context.Background(), mcp.ListToolsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	readOnly := map[string]bool{"get_status": true, "get_display": true, "show_markdown": false, "show_image": false, "clear": false, "list_history": true, "reshow": false,
		"render_preview": true, "save_baseline": false, "activate_baseline": false, "list_baselines": true, "delete_baseline": false,
		"set_provider": false, "list_providers": true, "get_provider_data": true, "delete_provider": false,
		"set_schedule": false, "get_schedule": true, "set_settings": false, "get_settings": true}
	// Open world: the tool can reach outside the daemon, i.e. it fetches an
	// image URL or renders a template (which may call providers and fetch
	// https: images). reshow and clear only use stored frames.
	openWorld := map[string]bool{"show_markdown": true, "show_image": true, "render_preview": true,
		"save_baseline": true, "activate_baseline": true, "set_schedule": true, "set_settings": true,
		"set_provider": true, "get_provider_data": true, "delete_provider": true}
	for _, tool := range tools.Tools {
		if !strings.HasPrefix(tool.Description, "Use ") {
			t.Errorf("%s: description should lead with routing guidance (\"Use ...\"), got %q", tool.Name, tool.Description)
		}
		ro := tool.Annotations.ReadOnlyHint
		if ro == nil || *ro != readOnly[tool.Name] {
			t.Errorf("%s: readOnlyHint = %v, want %v", tool.Name, ro, readOnly[tool.Name])
		}
		if d := tool.Annotations.DestructiveHint; readOnly[tool.Name] && (d == nil || *d) {
			t.Errorf("%s: read-only tool must set destructiveHint=false explicitly, got %v", tool.Name, d)
		}
		ow := tool.Annotations.OpenWorldHint
		if ow == nil || *ow != openWorld[tool.Name] {
			t.Errorf("%s: openWorldHint = %v, want %v", tool.Name, ow, openWorld[tool.Name])
		}
	}
	for _, tool := range tools.Tools {
		if tool.Name == "show_markdown" {
			for _, must := range []string{"800x480", "no header"} {
				if !strings.Contains(tool.Description, must) {
					t.Errorf("show_markdown description missing %q", must)
				}
			}
		}
	}
}

func imageContent(t *testing.T, res *mcp.CallToolResult) []byte {
	t.Helper()
	for _, c := range res.Content {
		if img, ok := mcp.AsImageContent(c); ok {
			if img.MIMEType != "image/png" {
				t.Fatalf("image mime = %q, want image/png", img.MIMEType)
			}
			data, err := base64.StdEncoding.DecodeString(img.Data)
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
	}
	t.Fatalf("no image content in %+v", res.Content)
	return nil
}

func textContent(res *mcp.CallToolResult) string {
	for _, c := range res.Content {
		if txt, ok := mcp.AsTextContent(c); ok {
			return txt.Text
		}
	}
	return ""
}
