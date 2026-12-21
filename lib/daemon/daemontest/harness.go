// Package daemontest is the shared test harness for the epd v2 server.
//
// It builds a daemon.Server in-process with a recording fake Panel, a
// controllable fake Clock and a temporary state directory, serves it on an
// httptest server, and drives it only through its public HTTP API (REST and
// MCP). Every server behaviour test should start with:
//
//	h := daemontest.New(t)
//
// then act through h.REST / h.MCP and assert on responses, h.Panel.Writes()
// and, for restart tests, a second harness built WithStateDir(h.StateDir).
package daemontest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/clock"
	"github.com/justmiles/epd/lib/daemon"
	"github.com/justmiles/epd/lib/panel"
	"github.com/justmiles/epd/lib/providers"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
)

// Epoch is the fake clock's starting time.
var Epoch = time.Date(2026, time.January, 2, 15, 4, 5, 0, time.UTC)

// Harness is a running in-process server plus handles on its fakes.
type Harness struct {
	Server   *daemon.Server
	Panel    *panel.Fake
	Clock    *clock.Fake
	StateDir string
	// URL is the base URL of the httptest server (no trailing slash).
	URL string
	// Token is the configured API token ("" means open access). REST and
	// MCP helpers send it automatically.
	Token string
}

type config struct {
	width, height  int
	token          string
	stateDir       string
	clock          *clock.Fake
	httpClient     *http.Client
	minInterval    time.Duration
	renderInterval time.Duration
	endpoints      providers.Endpoints
	location       *time.Location
	refresh        daemon.RefreshTuning
	defaultTTL     time.Duration
}

// Option customises the harness.
type Option func(*config)

// WithToken configures the server's API token; the harness helpers send it.
func WithToken(token string) Option { return func(c *config) { c.token = token } }

// WithPanelSize overrides the fake panel's dimensions (default 800x480).
func WithPanelSize(w, h int) Option { return func(c *config) { c.width, c.height = w, h } }

// WithStateDir reuses an existing state directory, e.g. to simulate a restart.
func WithStateDir(dir string) Option { return func(c *config) { c.stateDir = dir } }

// WithClock shares a fake clock, e.g. across a simulated restart.
func WithClock(c *clock.Fake) Option { return func(cfg *config) { cfg.clock = c } }

// WithHTTPClient sets the client the server uses for outbound fetches
// (e.g. an httptest TLS server's Client() standing in for remote images).
func WithHTTPClient(c *http.Client) Option { return func(cfg *config) { cfg.httpClient = c } }

// WithMinInterval sets the minimum time between panel writes (default
// daemon.DefaultMinInterval).
func WithMinInterval(d time.Duration) Option { return func(c *config) { c.minInterval = d } }

// WithRefreshTuning sets the partial/full refresh tuning (zero fields take
// daemon.DefaultRefreshTuning).
func WithRefreshTuning(t daemon.RefreshTuning) Option { return func(c *config) { c.refresh = t } }

// WithRenderInterval sets how often the active baseline is re-rendered
// (default daemon.DefaultRenderInterval).
func WithRenderInterval(d time.Duration) Option { return func(c *config) { c.renderInterval = d } }

// WithProviderEndpoints points the weather backends (Open-Meteo forecast
// and geocoding, OpenWeatherMap) at test servers.
func WithProviderEndpoints(e providers.Endpoints) Option {
	return func(c *config) { c.endpoints = e }
}

// WithLocation seeds the server timezone (default UTC), as `epd serve`
// does from EPD_TIMEZONE. A timezone set through set_settings wins.
func WithLocation(loc *time.Location) Option { return func(c *config) { c.location = loc } }

// New starts a server for the duration of the test.
func New(t testing.TB, opts ...Option) *Harness {
	t.Helper()
	cfg := config{width: 800, height: 480}
	for _, o := range opts {
		o(&cfg)
	}
	if cfg.stateDir == "" {
		cfg.stateDir = t.TempDir()
	}
	if cfg.clock == nil {
		cfg.clock = clock.NewFake(Epoch)
	}
	p := panel.NewFake(cfg.width, cfg.height)

	srv, err := daemon.New(daemon.Options{
		Panel:          p,
		Clock:          cfg.clock,
		StateDir:       cfg.stateDir,
		Token:          cfg.token,
		HTTPClient:     cfg.httpClient,
		MinInterval:    cfg.minInterval,
		RenderInterval: cfg.renderInterval,
		Location:       cfg.location,
		Refresh:        cfg.refresh,
		DefaultTTL:     cfg.defaultTTL,
		SkipFsync:      true,
		// Never reach real services from tests: unset endpoints fail fast.
		ProviderEndpoints: withUnreachable(cfg.endpoints),
	})
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}
	t.Cleanup(srv.Close)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	return &Harness{
		Server:   srv,
		Panel:    p,
		Clock:    cfg.clock,
		StateDir: cfg.stateDir,
		URL:      ts.URL,
		Token:    cfg.token,
	}
}

// unreachable is a base URL that refuses connections immediately.
const unreachable = "http://127.0.0.1:1"

func withUnreachable(e providers.Endpoints) providers.Endpoints {
	for _, f := range []*string{&e.OpenMeteo, &e.Geocoding, &e.OpenWeatherMap} {
		if *f == "" {
			*f = unreachable
		}
	}
	return e
}

// Response is a fully read HTTP response.
type Response struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

// JSON decodes the body into v, failing the test on error.
func (r *Response) JSON(t testing.TB, v any) {
	t.Helper()
	if err := json.Unmarshal(r.Body, v); err != nil {
		t.Fatalf("decode %s: %v", r.Body, err)
	}
}

// REST calls the REST API with the harness token. A non-nil body is sent as
// JSON.
func (h *Harness) REST(t testing.TB, method, path string, body any) *Response {
	t.Helper()
	return h.RESTWithToken(t, h.Token, method, path, body)
}

// RESTWithToken calls the REST API with an explicit bearer token ("" sends
// no Authorization header).
func (h *Harness) RESTWithToken(t testing.TB, token, method, path string, body any) *Response {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, h.URL+path, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return &Response{StatusCode: resp.StatusCode, Header: resp.Header, Body: data}
}

// MCP returns an initialized MCP client connected over Streamable HTTP with
// the harness token. It is closed when the test ends.
func (h *Harness) MCP(t testing.TB) *client.Client {
	t.Helper()
	c, err := h.MCPWithToken(t, h.Token)
	if err != nil {
		t.Fatalf("MCP connect: %v", err)
	}
	return c
}

// MCPWithToken connects and initializes an MCP client with an explicit
// bearer token ("" sends none), returning the error instead of failing.
func (h *Harness) MCPWithToken(t testing.TB, token string) (*client.Client, error) {
	t.Helper()
	var opts []transport.StreamableHTTPCOption
	if token != "" {
		opts = append(opts, transport.WithHTTPHeaders(map[string]string{"Authorization": "Bearer " + token}))
	}
	c, err := client.NewStreamableHttpClient(h.URL+daemon.MCPPath, opts...)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { _ = c.Close() })
	ctx := context.Background()
	if err := c.Start(ctx); err != nil {
		return nil, err
	}
	init := mcp.InitializeRequest{}
	init.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	init.Params.ClientInfo = mcp.Implementation{Name: "daemontest", Version: "0"}
	if _, err := c.Initialize(ctx, init); err != nil {
		return nil, err
	}
	return c, nil
}

// CallTool calls an MCP tool and fails the test on a transport error. Tool
// level errors are returned in the result (IsError).
func CallTool(t testing.TB, c *client.Client, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	req := mcp.CallToolRequest{}
	req.Params.Name = name
	req.Params.Arguments = args
	res, err := c.CallTool(context.Background(), req)
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	return res
}

// WithDefaultTTL sets the default TTL for pushes sent without one, as
// `epd serve` does from EPD_DEFAULT_TTL (default: none, pushes stay).
func WithDefaultTTL(d time.Duration) Option { return func(c *config) { c.defaultTTL = d } }
