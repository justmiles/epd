package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// Preview is a render_preview result. PNG is the content at its natural
// height (taller than the panel when OverflowPx > 0).
type Preview struct {
	OverflowPx int      `json:"overflow_px"`
	Warnings   []string `json:"warnings"`
	PNG        []byte   `json:"image_png"`
}

// PreviewBaseline renders a template with live data without showing or
// storing it.
func (c *Client) PreviewBaseline(ctx context.Context, template string) (*Preview, error) {
	var res Preview
	body := map[string]string{"template": template}
	if _, err := c.do(ctx, http.MethodPost, "/baselines/preview", body, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// Baseline is a saved baseline.
type Baseline struct {
	Name     string    `json:"name"`
	Active   bool      `json:"active"`
	SavedAt  time.Time `json:"saved_at"`
	Template string    `json:"template"`
}

// SavedBaseline is a save_baseline result.
type SavedBaseline struct {
	Baseline Baseline `json:"baseline"`
	Warnings []string `json:"warnings"`
	PNG      []byte   `json:"image_png"`
}

// SaveBaseline validates and stores a template under name (it does not
// activate it).
func (c *Client) SaveBaseline(ctx context.Context, name, template string) (*SavedBaseline, error) {
	var res SavedBaseline
	body := map[string]string{"template": template}
	if _, err := c.do(ctx, http.MethodPut, "/baselines/"+url.PathEscape(name), body, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// ActivateBaseline renders and shows a saved baseline.
func (c *Client) ActivateBaseline(ctx context.Context, name string) (*Status, error) {
	return c.push(ctx, "/baselines/"+url.PathEscape(name)+"/activate", nil)
}

// BaselineList is the saved baselines, sorted by name.
type BaselineList struct {
	Active    string     `json:"active"`
	Baselines []Baseline `json:"baselines"`
}

// Baselines lists saved baselines.
func (c *Client) Baselines(ctx context.Context) (*BaselineList, error) {
	var res BaselineList
	if _, err := c.do(ctx, http.MethodGet, "/baselines", nil, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// DeleteBaseline removes a saved baseline and returns the remaining ones.
func (c *Client) DeleteBaseline(ctx context.Context, name string) (*BaselineList, error) {
	var res BaselineList
	if _, err := c.do(ctx, http.MethodDelete, "/baselines/"+url.PathEscape(name), nil, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// ProviderSet is a set_provider request. In Secrets a non-empty value sets
// a secret, an empty one (or nil) deletes it, and omitted names are kept.
type ProviderSet struct {
	Name    string             `json:"-"`
	Type    string             `json:"type"`
	Config  json.RawMessage    `json:"config,omitempty"`
	Secrets map[string]*string `json:"secrets,omitempty"`
}

// Provider is a configured provider instance; secret values read "set".
type Provider struct {
	Name      string            `json:"name"`
	Type      string            `json:"type"`
	Config    json.RawMessage   `json:"config"`
	Secrets   map[string]string `json:"secrets"`
	TTL       string            `json:"cache_ttl"`
	FetchedAt *time.Time        `json:"fetched_at,omitempty"`
	Stale     bool              `json:"stale"`
	Error     string            `json:"error,omitempty"`
}

// ProviderList is the configured providers and the available types.
type ProviderList struct {
	Providers []Provider `json:"providers"`
	Types     []string   `json:"types"`
}

// SetProvider creates or replaces a provider instance.
func (c *Client) SetProvider(ctx context.Context, in ProviderSet) (*Provider, error) {
	var res Provider
	if _, err := c.do(ctx, http.MethodPut, "/providers/"+url.PathEscape(in.Name), in, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// Providers lists provider instances.
func (c *Client) Providers(ctx context.Context) (*ProviderList, error) {
	var res ProviderList
	if _, err := c.do(ctx, http.MethodGet, "/providers", nil, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// DeleteProvider removes a provider instance and returns the remaining ones.
func (c *Client) DeleteProvider(ctx context.Context, name string) (*ProviderList, error) {
	var res ProviderList
	if _, err := c.do(ctx, http.MethodDelete, "/providers/"+url.PathEscape(name), nil, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// ProviderData returns a provider's current data as the server's JSON.
func (c *Client) ProviderData(ctx context.Context, name string) (json.RawMessage, error) {
	return c.do(ctx, http.MethodGet, "/providers/"+url.PathEscape(name)+"/data", nil, nil)
}

// SetSchedule replaces the schedule with a {"rules": [...], "default": ...}
// document and returns the server's view of it as JSON.
func (c *Client) SetSchedule(ctx context.Context, schedule json.RawMessage) (json.RawMessage, error) {
	return c.do(ctx, http.MethodPut, "/schedule", schedule, nil)
}

// Schedule returns the schedule and its state as JSON.
func (c *Client) Schedule(ctx context.Context) (json.RawMessage, error) {
	return c.do(ctx, http.MethodGet, "/schedule", nil, nil)
}

// Settings returns the server settings as JSON.
func (c *Client) Settings(ctx context.Context) (json.RawMessage, error) {
	return c.do(ctx, http.MethodGet, "/settings", nil, nil)
}

// SetSettings applies a partial settings update (omitted fields are kept)
// and returns the resulting settings as JSON.
func (c *Client) SetSettings(ctx context.Context, change map[string]any) (json.RawMessage, error) {
	return c.do(ctx, http.MethodPatch, "/settings", change, nil)
}
