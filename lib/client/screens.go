package client

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// ImagePush is a show_image request: PNG bytes or a URL, not both.
// NoDither switches Floyd-Steinberg dithering off (threshold instead).
type ImagePush struct {
	PNG      []byte
	URL      string
	NoDither bool
	Title    string
	Source   string
	TTL      string
	Refresh  string
}

// PushImage shows an image, scaled to fit the panel.
func (c *Client) PushImage(ctx context.Context, in ImagePush) (*Status, error) {
	body := struct {
		PNG     []byte `json:"png,omitempty"`
		URL     string `json:"url,omitempty"`
		Dither  *bool  `json:"dither,omitempty"`
		Title   string `json:"title,omitempty"`
		Source  string `json:"source,omitempty"`
		TTL     string `json:"ttl,omitempty"`
		Refresh string `json:"refresh,omitempty"`
	}{PNG: in.PNG, URL: in.URL, Title: in.Title, Source: in.Source, TTL: in.TTL, Refresh: in.Refresh}
	if in.NoDither {
		f := false
		body.Dither = &f
	}
	return c.push(ctx, "/screens/image", body)
}

// Clear blanks the panel until something else is shown. Source is
// recorded with the screen (optional).
func (c *Client) Clear(ctx context.Context, source string) (*Status, error) {
	body := struct {
		Source string `json:"source,omitempty"`
	}{source}
	var st Status
	if _, err := c.do(ctx, http.MethodPost, "/screens/clear", body, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// Display returns the frame on the panel now, as PNG.
func (c *Client) Display(ctx context.Context) ([]byte, error) {
	return c.do(ctx, http.MethodGet, "/display", nil, nil)
}

// HistoryEntry is one rendered screen, newest first in History.
type HistoryEntry struct {
	ID     string    `json:"id"`
	Kind   string    `json:"kind"`
	Source string    `json:"source,omitempty"`
	Title  string    `json:"title,omitempty"`
	Time   time.Time `json:"time"`
}

// History lists recently rendered screens, newest first.
func (c *Client) History(ctx context.Context) ([]HistoryEntry, error) {
	var res struct {
		Entries []HistoryEntry `json:"entries"`
	}
	if _, err := c.do(ctx, http.MethodGet, "/history", nil, &res); err != nil {
		return nil, err
	}
	return res.Entries, nil
}

// Reshow redisplays a history entry's frame unchanged, with an optional TTL.
func (c *Client) Reshow(ctx context.Context, id, ttl string) (*Status, error) {
	body := struct {
		TTL string `json:"ttl,omitempty"`
	}{ttl}
	return c.push(ctx, "/history/"+url.PathEscape(id)+"/reshow", body)
}
