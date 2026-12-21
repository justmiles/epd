// Package client is a Go client for the epd server's REST API (/api/v1).
// The epd CLI commands other than serve are thin wrappers around it.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// APIPrefix is the REST API path prefix.
const APIPrefix = "/api/v1"

// Client talks to one server.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// New returns a client for the server at baseURL (e.g. http://pi:8080).
// A non-empty token is sent as "Authorization: Bearer <token>".
func New(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		http:    &http.Client{Timeout: 2 * time.Minute},
	}
}

// APIError is a non-2xx response from the server.
type APIError struct {
	StatusCode int
	Message    string
	// OverflowPx is how many pixels too tall rejected content was (0 when
	// the error is not an overflow).
	OverflowPx int
	// PreviewPNG is the rejected content at its natural height, for
	// overflow errors.
	PreviewPNG []byte
}

func (e *APIError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.StatusCode)
	}
	msg = fmt.Sprintf("server: %s (HTTP %d)", msg, e.StatusCode)
	if e.OverflowPx > 0 {
		msg += fmt.Sprintf(" [overflow %d px]", e.OverflowPx)
	}
	return msg
}

// do sends a request with an optional JSON body and decodes a JSON
// response into out (if non-nil). It returns the raw body as well.
func (c *Client) do(ctx context.Context, method, path string, in, out any) ([]byte, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+APIPrefix+path, body)
	if err != nil {
		return nil, err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		apiErr := &APIError{StatusCode: resp.StatusCode}
		var e struct {
			Error      string `json:"error"`
			OverflowPx int    `json:"overflow_px"`
			PreviewPNG []byte `json:"preview_png"`
		}
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			apiErr.Message, apiErr.OverflowPx, apiErr.PreviewPNG = e.Error, e.OverflowPx, e.PreviewPNG
		} else {
			apiErr.Message = strings.TrimSpace(string(data))
		}
		return nil, apiErr
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return nil, fmt.Errorf("decode %s %s response: %w", method, path, err)
		}
	}
	return data, nil
}

// Status is what the panel shows now (get_status).
type Status struct {
	Kind      string     `json:"kind"`
	Title     string     `json:"title,omitempty"`
	Source    string     `json:"source,omitempty"`
	PushedAt  *time.Time `json:"pushed_at,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	HistoryID string     `json:"history_id,omitempty"`
	Baseline  *struct {
		Name       string     `json:"name"`
		RenderedAt *time.Time `json:"rendered_at,omitempty"`
		Error      string     `json:"error,omitempty"`
	} `json:"baseline,omitempty"`
	Schedule *ScheduleStatus `json:"schedule,omitempty"`
	Panel    struct {
		Width  int `json:"width"`
		Height int `json:"height"`
	} `json:"panel"`
}

// pushResponse is the body of a successful push.
type pushResponse struct {
	Status   Status `json:"status"`
	ImagePNG []byte `json:"image_png"`
}

// Status returns what the panel shows now.
func (c *Client) Status(ctx context.Context) (*Status, error) {
	var st Status
	if _, err := c.do(ctx, http.MethodGet, "/status", nil, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// MarkdownPush is a show_markdown request. TTL is a Go duration ("10m");
// empty means no expiry. Refresh is auto (default), partial or full.
type MarkdownPush struct {
	Template string `json:"template"`
	Title    string `json:"title,omitempty"`
	Source   string `json:"source,omitempty"`
	TTL      string `json:"ttl,omitempty"`
	Refresh  string `json:"refresh,omitempty"`
}

// PushMarkdown renders and shows a Markdown template.
func (c *Client) PushMarkdown(ctx context.Context, in MarkdownPush) (*Status, error) {
	return c.push(ctx, "/screens/markdown", in)
}

func (c *Client) push(ctx context.Context, path string, in any) (*Status, error) {
	var res pushResponse
	if _, err := c.do(ctx, http.MethodPost, path, in, &res); err != nil {
		return nil, err
	}
	return &res.Status, nil
}

// ScheduleStatus is the schedule state.
type ScheduleStatus struct {
	CurrentRule *int       `json:"current_rule"`
	Baseline    string     `json:"baseline"`
	NextChange  *time.Time `json:"next_change,omitempty"`
	ManualHold  bool       `json:"manual_hold"`
	HoldUntil   *time.Time `json:"hold_until,omitempty"`
	Error       string     `json:"error,omitempty"`
}
