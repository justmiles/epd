package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/justmiles/epd/lib/providers"
	"github.com/mark3labs/mcp-go/mcp"
)

// Providers: the daemon side of lib/providers. The registry (c.providers)
// owns instances, caching, secrets and redaction; this file adapts it to
// core operations (set_provider, list_providers, get_provider_data,
// delete_provider) with their REST routes and MCP tools. Template data
// comes from c.providers.TemplateData in pipeline.go.

// maxProviderDataBytes bounds get_provider_data output; larger data is
// truncated (long lists and strings shortened) for authoring.
const maxProviderDataBytes = 32 << 10

// providerError maps registry errors to the daemon's error contract.
func providerError(err error) error {
	var (
		arg *providers.ArgError
		nf  *providers.NotFoundError
	)
	switch {
	case errors.As(err, &arg):
		return &argError{arg.Error()}
	case errors.As(err, &nf):
		return &notFoundError{nf.Error()}
	}
	return err
}

// providerList is the list_providers result.
type providerList struct {
	Providers []providers.Summary `json:"providers"`
	Types     []string            `json:"types"`
}

func (c *core) listProviders() providerList {
	return providerList{Providers: c.providers.List(), Types: providers.Types()}
}

// setProvider creates or replaces a provider instance, then re-renders the
// active baseline with the new data.
func (c *core) setProvider(in providers.SetInput) (providers.Summary, error) {
	if _, err := c.providers.Set(in, c.clock.Now()); err != nil {
		return providers.Summary{}, providerError(err)
	}
	c.rerenderActive()
	for _, s := range c.providers.List() {
		if s.Name == in.Name {
			return s, nil
		}
	}
	return providers.Summary{}, &notFoundError{fmt.Sprintf("provider %q was deleted meanwhile", in.Name)}
}

func (c *core) deleteProvider(name string) (providerList, error) {
	if err := c.providers.Delete(name); err != nil {
		return providerList{}, providerError(err)
	}
	c.rerenderActive()
	return c.listProviders(), nil
}

// providerData is the get_provider_data result.
type providerData struct {
	providers.Snapshot
	Truncated bool `json:"truncated,omitempty"`
}

func (c *core) getProviderData(name string) (providerData, error) {
	s, err := c.providers.Get(c.clock.Now(), name)
	if err != nil {
		return providerData{}, providerError(err)
	}
	out := providerData{Snapshot: s}
	for _, lim := range []struct{ items, chars int }{{20, 500}, {5, 120}, {2, 40}} {
		if b, err := json.Marshal(out.Data); err != nil || len(b) <= maxProviderDataBytes {
			break
		}
		out.Data, out.Truncated = truncate(s.Data, lim.items, lim.chars), true
	}
	return out, nil
}

// truncate shortens lists to items entries and strings to chars runes.
func truncate(v any, items, chars int) any {
	switch t := v.(type) {
	case string:
		if r := []rune(t); len(r) > chars {
			return string(r[:chars]) + "..."
		}
		return t
	case []any:
		n := min(len(t), items)
		out := make([]any, 0, n+1)
		for _, x := range t[:n] {
			out = append(out, truncate(x, items, chars))
		}
		if len(t) > n {
			out = append(out, fmt.Sprintf("... %d more items", len(t)-n))
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = truncate(x, items, chars)
		}
		return out
	}
	return v
}

// rerenderActive re-renders the active baseline now (provider config
// changed). Call without c.mu held.
func (c *core) rerenderActive() {
	c.mu.Lock()
	name, gen := c.baselines.Active, c.baselineGen
	src := c.baselines.Baselines[name].Template
	closed := c.closed
	c.mu.Unlock()
	if name == "" || closed {
		return
	}
	c.rerender(gen, src)
}

// --- REST ---

func mountProviderREST(mux *http.ServeMux, c *core) {
	mux.HandleFunc("GET "+APIPrefix+"/providers", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, c.listProviders())
	})
	mux.HandleFunc("PUT "+APIPrefix+"/providers/{name}", func(w http.ResponseWriter, r *http.Request) {
		var in providers.SetInput
		if !decodeOptional(w, r, &in) {
			return
		}
		in.Name = r.PathValue("name")
		res, err := c.setProvider(in)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
	mux.HandleFunc("DELETE "+APIPrefix+"/providers/{name}", func(w http.ResponseWriter, r *http.Request) {
		res, err := c.deleteProvider(r.PathValue("name"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
	mux.HandleFunc("GET "+APIPrefix+"/providers/{name}/data", func(w http.ResponseWriter, r *http.Request) {
		res, err := c.getProviderData(r.PathValue("name"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
}

// --- MCP ---

const providerTypesDoc = "Types: " +
	"http_json {url, method (GET default), headers {name: value}, body, cache_ttl (default \"5m\")}: fetches JSON and exposes it as-is. " +
	"weather {location (place name, ZIP or \"lat,lon\"), country (ISO code, optional), units (\"metric\" default or \"imperial\"), " +
	"language (OpenWeatherMap only), backend (\"open-meteo\" default, no key; or \"openweathermap\" with secret api_key), days (1-5, default 3), " +
	"cache_ttl (default \"10m\")}: normalized fields temperature, feels_like, high, low, humidity, wind_speed, wind_direction, conditions, " +
	"icon (an icon: name, e.g. ![](icon:{{ .weather.icon }}){width=64}; or draw a whole card with ![](widget:weather?provider=NAME&size=300x150)), is_day, units {temperature, wind_speed}, sunrise, sunset, location, " +
	"updated_at, daily [{date, high, low, icon, conditions, precip_probability}], stale, error."

func providerMCPTools(c *core) []mcpTool {
	nameParam := func(what string) mcp.ToolOption {
		return mcp.WithString("name", mcp.Required(), mcp.Description(what))
	}
	return []mcpTool{
		{
			tool: mcp.NewTool("set_provider",
				mcp.WithDescription(
					"Use this to give templates live data (weather, a task list, any JSON API): creates or replaces a named provider instance. "+
						"Templates read it as {{ .<name>.<field> }}; call get_provider_data next to see the field names. "+
						"Put API keys and tokens in secrets (write-only: never shown again, listed only as \"set\") and reference them "+
						"from config strings as ${secrets.NAME}, e.g. headers {\"Authorization\": \"Bearer ${secrets.token}\"}. "+
						"Data is cached for cache_ttl; when a fetch fails templates keep the last data and "+
						"{{ .providers.<name>.stale }} / {{ .providers.<name>.error }} are set. The active baseline re-renders after a change. "+
						providerTypesDoc),
				nameParam("Instance name: lowercase letters, digits and '_' (e.g. weather, tasks). Setting an existing name replaces its config."),
				mcp.WithString("type", mcp.Required(), mcp.Description("Provider type: http_json or weather.")),
				mcp.WithObject("config", mcp.Description("Type-specific config object (see the tool description). Replaces the previous config.")),
				mcp.WithObject("secrets", mcp.Description(
					"Secret values by name, e.g. {\"token\": \"...\"}. Merged into the instance's secrets; an empty string deletes one.")),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
			),
			handler: func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				var in providers.SetInput
				args, _ := json.Marshal(req.GetArguments())
				if err := json.Unmarshal(args, &in); err != nil {
					return nil, &argError{"set_provider: " + err.Error()}
				}
				res, err := c.setProvider(in)
				if err != nil {
					return mcpError(err)
				}
				return mcpJSON(res)
			},
		},
		{
			tool: mcp.NewTool("list_providers",
				mcp.WithDescription("Use this to see the configured provider instances (name, type, config, which secrets are set, "+
					"last fetch time, stale/error) and the available provider types."),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(false),
			),
			handler: func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return mcpJSON(c.listProviders())
			},
		},
		{
			tool: mcp.NewTool("get_provider_data",
				mcp.WithDescription("Use this before writing a template against a provider, to learn its field names: returns the data "+
					"templates see as {{ .<name> }} (fetching it if the cache is empty or expired), with fetched_at, stale and error. "+
					"Large data is truncated (truncated: true); templates still get all of it."),
				nameParam("Provider instance name (see list_providers)."),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
			),
			handler: func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				name, err := req.RequireString("name")
				if err != nil {
					return nil, fmt.Errorf("get_provider_data: %w", err)
				}
				res, err := c.getProviderData(name)
				if err != nil {
					return mcpError(err)
				}
				return mcpJSON(res)
			},
		},
		{
			tool: mcp.NewTool("delete_provider",
				mcp.WithDescription("Use this to remove a provider instance and its secrets. Templates that use it will show missing values; "+
					"the active baseline re-renders."),
				nameParam("Provider instance name to delete."),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
			),
			handler: func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				name, err := req.RequireString("name")
				if err != nil {
					return nil, fmt.Errorf("delete_provider: %w", err)
				}
				res, err := c.deleteProvider(strings.TrimSpace(name))
				if err != nil {
					return mcpError(err)
				}
				return mcpJSON(res)
			},
		},
	}
}
