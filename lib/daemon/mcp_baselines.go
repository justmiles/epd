package daemon

import (
	"context"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"
)

// templateSyntax is the template guidance shared by tool descriptions.
const templateSyntax = "Templates are Go text/template producing GitHub Flavored Markdown, with Sprig functions plus " +
	"where (where \"field\" value list), sortBy (sortBy \"field\" list, \"-field\" for descending), " +
	"groupBy (groupBy \"field\" list -> [{key, items}]) and tz (now | tz \"Europe/Paris\"). " +
	"Data: {{ .time.now }} (server timezone) and {{ .time.timezone }}, plus each provider instance by name ({{ .weather.temperature }}; " +
	"see list_providers / get_provider_data), with {{ .providers.<name>.stale }} and .error when its last fetch failed. " +
	"Layout: \":::columns 1fr 2fr\", \":::col\" before each column, \":::\" to close. " +
	"Images: ![](icon:NAME){width=N}, https: and data: PNGs, and widgets ![](widget:NAME?size=WxH): calendar, clock, " +
	"date (large weekday/day/month block), text (&text={{ urlquery $msg }}, as large as fits), weather (&provider=NAME); " +
	"any widget takes &invert=true for white on black. Body text has one size; use widget:text for big text. " +
	"Bound list lengths (e.g. first 8) so content fits."

// baselineMCPTools are the baseline tools (save, preview, activate, list,
// delete). REST equivalents are under /api/v1/baselines.
func baselineMCPTools(c *core, w, h int) []mcpTool {
	nameParam := func(what string) mcp.ToolOption {
		return mcp.WithString("name", mcp.Required(), mcp.Description(what))
	}
	return []mcpTool{
		{
			tool: mcp.NewTool("render_preview",
				mcp.WithDescription(fmt.Sprintf(
					"Use this to iterate on a baseline (or templated push) before saving it: renders the template with live data "+
						"and returns the image plus a JSON report {overflow_px, warnings}, without changing the display or saving anything. "+
						"The %dx%d screen has no chrome; content taller than %dpx is reported as overflow and the image shows its full height. %s",
					w, h, h, templateSyntax)),
				mcp.WithString("template", mcp.Required(), mcp.Description("Template producing the whole screen's Markdown.")),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
			),
			handler: func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				tmpl, err := req.RequireString("template")
				if err != nil {
					return nil, fmt.Errorf("render_preview: %w", err)
				}
				res, err := c.renderPreview(previewInput{Template: tmpl})
				if err != nil {
					return mcpError(err)
				}
				return mcpWithImage(res, res.PNG)
			},
		},
		{
			tool: mcp.NewTool("save_baseline",
				mcp.WithDescription(
					"Use this to store a named default screen (e.g. \"tasks\", \"focus\", \"away\") that shows whenever no push is active. "+
						"The template is validated: template errors (with line number) and content that overflows the screen are rejected "+
						"and nothing is saved. Saving does not activate it unless it is already the active baseline, in which case the "+
						"display updates. Preview with render_preview first; activate with activate_baseline. "+templateSyntax),
				nameParam("Baseline name: letters, digits, '-' or '_'. Saving an existing name replaces it."),
				mcp.WithString("template", mcp.Required(), mcp.Description("Template producing the whole screen's Markdown.")),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
			),
			handler: func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				name, err := req.RequireString("name")
				if err != nil {
					return nil, fmt.Errorf("save_baseline: %w", err)
				}
				tmpl, err := req.RequireString("template")
				if err != nil {
					return nil, fmt.Errorf("save_baseline: %w", err)
				}
				res, err := c.saveBaseline(saveBaselineInput{Name: name, Template: tmpl})
				if err != nil {
					return mcpError(err)
				}
				return mcpWithImage(map[string]any{"baseline": res.Baseline, "warnings": res.Warnings}, res.PNG)
			},
		},
		{
			tool: mcp.NewTool("activate_baseline",
				mcp.WithDescription(fmt.Sprintf(
					"Use this to make a saved baseline the default screen and show it now, replacing whatever is showing "+
						"(including a push). It re-renders every %s (the panel only updates when the image changed); pushes that expire return to it. "+
						"If a later re-render fails, the last good screen stays up with a small \"!\" in the corner and get_status reports the error. "+
						"A baseline that fails to render now is not activated. With a schedule (set_schedule) this is a manual hold "+
						"that lasts until the next schedule boundary. Returns the rendered image.", c.renderInterval)),
				nameParam("Name of a saved baseline (see list_baselines)."),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
			),
			handler: func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				name, err := req.RequireString("name")
				if err != nil {
					return nil, fmt.Errorf("activate_baseline: %w", err)
				}
				res, err := c.activateBaseline(baselineNameInput{Name: name})
				if err != nil {
					return mcpError(err)
				}
				return mcpWithImage(res.Status, res.PNG)
			},
		},
		{
			tool: mcp.NewTool("list_baselines",
				mcp.WithDescription("Use this to see the saved baselines (name, template, saved_at) and which one is active."),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(false),
			),
			handler: func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return mcpJSON(c.listBaselines())
			},
		},
		{
			tool: mcp.NewTool("delete_baseline",
				mcp.WithDescription(
					"Use this to remove a saved baseline. Deleting the active baseline leaves no baseline active: "+
						"the default screen becomes blank (a push that is showing stays). Activate another baseline afterwards if needed."),
				nameParam("Name of the baseline to delete."),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(false),
			),
			handler: func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				name, err := req.RequireString("name")
				if err != nil {
					return nil, fmt.Errorf("delete_baseline: %w", err)
				}
				res, err := c.deleteBaseline(baselineNameInput{Name: name})
				if err != nil {
					return mcpError(err)
				}
				return mcpJSON(res)
			},
		},
	}
}
