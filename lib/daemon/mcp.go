package daemon

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

const serverInstructions = `epd drives a %[1]dx%[2]d black-and-white e-paper display on the user's desk.
Call get_status first to see what is showing and the panel size. Use show_markdown to put a screen in front of the user; it returns the rendered image so you can confirm it. A push without a ttl clears itself after the server default_ttl (see get_settings; 15m unless changed) and the baseline returns. Pass a longer ttl for content that should stay up, or ttl "none" to keep it until replaced. The panel is redrawn at most every %[3]s: rapid pushes are coalesced to the newest, so get_display may briefly lag a push. Use get_display to see exactly what the user sees, and list_history + reshow to bring back an earlier screen.
When no push is showing, the active baseline shows: a named template screen (save_baseline, render_preview, activate_baseline) that re-renders on an interval; show_markdown accepts the same template syntax, rendered once.
Screens are tiny: keep content short (a heading, a few bullets or a small table). The Markdown owns the whole screen: no header, footer, date or margins are added.`

// newMCPHandler registers one MCP tool per core operation. To add a tool:
// add the operation to core, then add an mcpTool entry here (and the
// matching REST route in rest.go).
func newMCPHandler(c *core) http.Handler {
	w, h := c.panel.Width(), c.panel.Height()
	s := server.NewMCPServer("epd", "2",
		server.WithToolCapabilities(false),
		server.WithInstructions(fmt.Sprintf(serverInstructions, w, h, c.writer.minInterval)),
	)
	tools := append(mcpTools(c, w, h), baselineMCPTools(c, w, h)...)
	tools = append(tools, providerMCPTools(c)...)
	for _, t := range append(tools, scheduleMCPTools(c)...) {
		s.AddTool(t.tool, t.handler)
	}
	return server.NewStreamableHTTPServer(s)
}

type mcpTool struct {
	tool    mcp.Tool
	handler server.ToolHandlerFunc
}

func mcpTools(c *core, w, h int) []mcpTool {
	return []mcpTool{
		{
			tool: mcp.NewTool("show_markdown",
				mcp.WithDescription(fmt.Sprintf(
					"Use this to show the user something on their desk e-paper display: build results, a summary, a reminder. "+
						"Renders GitHub Flavored Markdown (headings, lists, tables, task lists, bold/italic, inline code) "+
						"to the %dx%d black-and-white screen and replaces whatever is showing. "+
						"Content owns the full screen: no header, footer or margins are added. "+
						"Keep it short; content taller than %dpx is rejected with the overflow in px and a preview image, "+
						"and nothing is displayed, so shorten and retry. Returns the rendered image. "+
						"Call get_status first if you need to know what is currently showing.", w, h, h)),
				mcp.WithString("template", mcp.Required(),
					mcp.Description("GitHub Flavored Markdown for the whole screen. Keep lists and tables short.")),
				mcp.WithString("title", mcp.Description("Short label for this screen, reported by get_status.")),
				mcp.WithString("source", mcp.Description("Who is pushing (e.g. your agent or tool name), reported by get_status.")),
				ttlParam(),
				refreshParam(),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
			),
			handler: func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				tmpl, err := req.RequireString("template")
				if err != nil {
					return nil, fmt.Errorf("show_markdown: %w", err)
				}
				res, err := c.showMarkdown(showMarkdownInput{
					Template: tmpl,
					Title:    req.GetString("title", ""),
					Source:   req.GetString("source", ""),
					TTL:      req.GetArguments()["ttl"],
					Refresh:  req.GetString("refresh", ""),
				})
				if err != nil {
					return mcpError(err)
				}
				return mcpWithImage(res.Status, res.PNG)
			},
		},
		{
			tool: mcp.NewTool("show_image",
				mcp.WithDescription(fmt.Sprintf(
					"Use this to show the user an image you already have, such as a chart or diagram you rendered, "+
						"on their desk e-paper display. Prefer show_markdown for text. "+
						"Takes a PNG as base64 or an https URL (give exactly one) and replaces whatever is showing. "+
						"The %dx%d screen is black and white: the image is scaled down to fit (never up), centred on white, "+
						"and dithered so greys and photos stay legible; set dither=false for line art or screenshots. "+
						"Returns the rendered image.", w, h)),
				mcp.WithString("png", mcp.Description("PNG image data, base64-encoded. Use this or url.")),
				mcp.WithString("url", mcp.Description("https URL of a PNG (or JPEG/GIF) to fetch. Use this or png.")),
				mcp.WithBoolean("dither", mcp.Description("Dither to 1-bit (default true). False thresholds instead, crisper for line art.")),
				mcp.WithString("title", mcp.Description("Short label for this screen, reported by get_status.")),
				mcp.WithString("source", mcp.Description("Who is pushing (e.g. your agent or tool name), reported by get_status.")),
				ttlParam(),
				refreshParam(),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
			),
			handler: func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				in := showImageInput{
					URL:     req.GetString("url", ""),
					Title:   req.GetString("title", ""),
					Source:  req.GetString("source", ""),
					TTL:     req.GetArguments()["ttl"],
					Refresh: req.GetString("refresh", ""),
				}
				dither := req.GetBool("dither", true)
				in.Dither = &dither
				if b64 := req.GetString("png", ""); b64 != "" {
					data, err := base64.StdEncoding.DecodeString(b64)
					if err != nil {
						return mcpError(&argError{"png is not valid base64: " + err.Error()})
					}
					in.PNG = data
				}
				res, err := c.showImage(ctx, in)
				if err != nil {
					return mcpError(err)
				}
				return mcpWithImage(res.Status, res.PNG)
			},
		},
		{
			tool: mcp.NewTool("clear",
				mcp.WithDescription(
					"Use this only when the user asks to blank the display. Replaces whatever is showing with a white screen "+
						"that stays until the next push. To put new content up, call show_markdown directly instead; it replaces the screen."),
				mcp.WithString("source", mcp.Description("Who is clearing (e.g. your agent or tool name), reported by get_status.")),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(false),
			),
			handler: func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				st, err := c.clear(clearInput{Source: req.GetString("source", "")})
				if err != nil {
					return mcpError(err)
				}
				return mcpJSON(st)
			},
		},
		{
			tool: mcp.NewTool("list_history",
				mcp.WithDescription(fmt.Sprintf(
					"Use this to find a screen shown earlier, e.g. to put it back with reshow. "+
						"Lists the last %d rendered screens, newest first, with id, kind, source, title and time.", historySize)),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(false),
			),
			handler: func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return mcpJSON(c.listHistory())
			},
		},
		{
			tool: mcp.NewTool("reshow",
				mcp.WithDescription(
					"Use this to put an earlier screen back exactly as it was, by its list_history id. "+
						"Shows the stored image unchanged (nothing is re-rendered) and replaces whatever is showing. "+
						"Returns the image."),
				mcp.WithString("id", mcp.Required(), mcp.Description("History entry id from list_history.")),
				ttlParam(),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(false),
			),
			handler: func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				id, err := req.RequireString("id")
				if err != nil {
					return nil, fmt.Errorf("reshow: %w", err)
				}
				res, err := c.reshow(reshowInput{ID: id, TTL: req.GetArguments()["ttl"]})
				if err != nil {
					return mcpError(err)
				}
				return mcpWithImage(res.Status, res.PNG)
			},
		},
		{
			tool: mcp.NewTool("get_status",
				mcp.WithDescription(
					"Use this before changing the display, to learn what is showing (kind none|push|clear, title, source, pushed_at, expires_at, history_id) "+
						"the active baseline and its last render error, the schedule state (current rule, next change, manual hold, last switch error), "+
						"recent provider fetch errors (provider_errors: name, redacted error, time) "+
						"and the panel's width and height in pixels. Size content from these dimensions rather than assuming them."),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(false),
			),
			handler: func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return mcpJSON(c.status())
			},
		},
		{
			tool: mcp.NewTool("get_display",
				mcp.WithDescription(
					"Use this to see exactly what the user sees: returns the frame currently on the e-paper panel as a PNG. "+
						"Check it before replacing content, or after show_markdown to verify layout."),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(false),
			),
			handler: func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				data, err := c.display()
				if err != nil {
					return mcpError(err)
				}
				return mcpWithImage(c.status(), data)
			},
		},
	}
}

// ttlParam is the optional TTL argument shared by every tool that shows a
// screen. Values are passed to core untouched (parseTTL validates them).
func ttlParam() mcp.ToolOption {
	return mcp.WithString("ttl", mcp.Description(
		"Optional time to live, as a duration (\"90s\", \"15m\", \"2h\") or seconds. When it expires the display returns "+
			"to its default screen, not to an earlier push. Omit it to use the server default_ttl (15m unless changed); "+
			"use \"none\" to keep the screen until replaced."))
}

// refreshParam is the optional refresh hint shared by every tool that
// renders a new screen. Values are passed to core untouched (parseRefresh
// validates them).
func refreshParam() mcp.ToolOption {
	return mcp.WithString("refresh",
		mcp.Enum(string(refreshAuto), string(refreshPartial), string(refreshFull)),
		mcp.Description(
			"How to redraw the e-paper panel. Omit it (auto) in almost all cases: small changes update quietly in place, "+
				"large ones redraw the whole screen with a brief flash. Use full for important content that must be unmistakable; "+
				"partial asks for a quiet in-place update even for a large change (may leave faint ghosting); "+
				"it still becomes a full redraw when one is due to clear accumulated ghosting."))
}

// mcpError maps core errors to MCP results. Argument errors are protocol
// errors; everything else is a tool-level error the model can react to.
// Overflow errors carry the preview image.
func mcpError(err error) (*mcp.CallToolResult, error) {
	var (
		arg *argError
		ovf *overflowError
	)
	switch {
	case errors.As(err, &arg):
		return nil, arg
	case errors.As(err, &ovf):
		res := mcp.NewToolResultError(ovf.Error())
		res.Content = append(res.Content, mcp.NewImageContent(base64.StdEncoding.EncodeToString(ovf.Preview), "image/png"))
		return res, nil
	default:
		return mcp.NewToolResultError(err.Error()), nil
	}
}

func mcpJSON(v any) (*mcp.CallToolResult, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return mcp.NewToolResultText(string(data)), nil
}

func mcpWithImage(v any, pngData []byte) (*mcp.CallToolResult, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return mcp.NewToolResultImage(string(data), base64.StdEncoding.EncodeToString(pngData), "image/png"), nil
}
