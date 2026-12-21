package daemon

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"
)

// scheduleMCPTools are the schedule and settings tools. REST equivalents
// are /api/v1/schedule (GET, PUT) and /api/v1/settings (GET, PATCH).
func scheduleMCPTools(c *core) []mcpTool {
	durationDesc := " Seconds (number) or a duration string like \"30s\", \"15m\"."
	return []mcpTool{
		{
			tool: mcp.NewTool("set_schedule",
				mcp.WithDescription(
					"Use this to switch baselines automatically by time of day, e.g. \"focus\" on weekday working hours and \"away\" otherwise. "+
						"Replaces the whole schedule and applies it now. Rules are checked in order and the first match wins; "+
						"when none matches the default applies. Times are in the server timezone (get_settings). "+
						"A manual activate_baseline holds only until the next rule boundary, then the schedule takes over again. "+
						"Every named baseline must already be saved. Send no rules and no default to turn the schedule off. "+
						"get_status reports the current rule, the next change and any manual hold."),
				mcp.WithArray("rules", mcp.Description("Ordered rules; first match wins."), mcp.Items(map[string]any{
					"type": "object",
					"properties": map[string]any{
						"baseline": map[string]any{"type": "string", "description": "Saved baseline to show."},
						"days": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
							"description": "Weekdays: mon, tue, wed, thu, fri, sat, sun. Omit for every day."},
						"start": map[string]any{"type": "string", "description": "Window start, HH:MM (24h)."},
						"end": map[string]any{"type": "string",
							"description": "Window end, HH:MM, exclusive; 24:00 for midnight. An end before start wraps past midnight."},
					},
					"required": []string{"baseline", "start", "end"},
				})),
				mcp.WithString("default", mcp.Description("Baseline shown when no rule matches. Omit to leave the active baseline alone then.")),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithIdempotentHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
			),
			handler: func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				var in scheduleInput
				if err := decodeArgs(req, &in); err != nil {
					return nil, fmt.Errorf("set_schedule: %w", err)
				}
				res, err := c.setSchedule(in)
				if err != nil {
					return mcpError(err)
				}
				return mcpJSON(res)
			},
		},
		{
			tool: mcp.NewTool("get_schedule",
				mcp.WithDescription("Use this to read the schedule (rules, default) and its state: current rule, next change, manual hold."),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(false),
			),
			handler: func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return mcpJSON(c.getSchedule())
			},
		},
		{
			tool: mcp.NewTool("get_settings",
				mcp.WithDescription(
					"Use this to read server settings: timezone (used by schedules and {{ .time.now }}), "+
						"render_interval (how often the active baseline re-renders), min_interval (minimum time between panel redraws), "+
						"default_ttl (how long a push without a ttl stays before the baseline returns; 0s = until replaced) "+
						"and refresh (partial_max_area, full_every, full_max_age: when updates use a partial refresh and when a full one clears ghosting)."),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(false),
			),
			handler: func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return mcpJSON(c.getSettings())
			},
		},
		{
			tool: mcp.NewTool("set_settings",
				mcp.WithDescription(
					"Use this to change server settings, e.g. set the timezone to where the display physically is. "+
						"Only the fields you pass change; changes persist across restarts. A timezone change re-evaluates the schedule "+
						"and re-renders the active baseline. Returns all settings."),
				mcp.WithString("timezone", mcp.Description("IANA timezone, e.g. \"America/Chicago\", \"Europe/Paris\", \"UTC\".")),
				mcp.WithAny("render_interval", mcp.Description(
					fmt.Sprintf("How often the active baseline re-renders (at least %s).", MinRenderInterval)+durationDesc)),
				mcp.WithAny("min_interval", mcp.Description(
					"Minimum time between panel redraws; faster pushes are coalesced to the newest."+durationDesc)),
				mcp.WithAny("default_ttl", mcp.Description(
					"How long a push or reshow sent without a ttl stays before the display returns to its baseline. "+
						"\"none\" or 0 makes such pushes stay until replaced."+durationDesc)),
				mcp.WithObject("refresh", mcp.Description("Partial/full refresh tuning; pass only the fields to change."),
					mcp.Properties(map[string]any{
						"partial_max_area": map[string]any{"type": "number",
							"description": "Largest changed area, as a fraction of the panel (0-1], that an auto refresh updates partially."},
						"full_every": map[string]any{"type": "integer",
							"description": "Force a full refresh after this many consecutive partial refreshes (clears ghosting)."},
						"full_max_age": map[string]any{
							"description": fmt.Sprintf("Force a full refresh once the last one is this old (at least %s).", MinFullMaxAge) + durationDesc},
					})),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithIdempotentHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
			),
			handler: func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				var in settingsInput
				if err := decodeArgs(req, &in); err != nil {
					return nil, fmt.Errorf("set_settings: %w", err)
				}
				res, err := c.setSettings(in)
				if err != nil {
					return mcpError(err)
				}
				return mcpJSON(res)
			},
		},
	}
}

// decodeArgs decodes a tool call's arguments into the core input struct
// (whose JSON tags match the tool's parameters).
func decodeArgs(req mcp.CallToolRequest, v any) error {
	data, err := json.Marshal(req.GetArguments())
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return &argError{"invalid arguments: " + err.Error()}
	}
	return nil
}
