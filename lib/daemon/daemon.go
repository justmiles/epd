// Package daemon is the epd v2 display server: the sole owner of the panel,
// exposing one set of operations over both a REST API and an MCP endpoint
// (Streamable HTTP) on a single http.Handler.
//
// Layout: core.go holds the operations (the one shared implementation);
// rest.go and mcp.go are thin adapters that decode arguments, call core and
// encode results; auth.go guards both. Tests drive the server only through
// the daemontest harness.
package daemon

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/justmiles/epd/lib/clock"
	"github.com/justmiles/epd/lib/panel"
	"github.com/justmiles/epd/lib/providers"
)

// MCPPath is where the MCP Streamable HTTP endpoint is mounted.
const MCPPath = "/mcp"

// APIPrefix is the REST API root.
const APIPrefix = "/api/v1"

// Options configures a Server.
type Options struct {
	// Panel is the display. It must already be initialized.
	Panel panel.Panel
	// Clock supplies time; defaults to clock.Real().
	Clock clock.Clock
	// StateDir holds persisted state. It is created if missing.
	StateDir string
	// Token, when non-empty, is required as a bearer token on every request.
	Token string
	// HTTPClient fetches remote images; defaults to http.DefaultClient.
	HTTPClient *http.Client
	// MinInterval is the minimum time between panel writes; writes sooner
	// than that are coalesced to the newest. Defaults to DefaultMinInterval.
	MinInterval time.Duration
	// Refresh tunes partial vs full refresh selection; zero fields take
	// DefaultRefreshTuning.
	Refresh RefreshTuning
	// DefaultTTL applies to pushes (and reshows) sent without a ttl. Zero
	// means they stay until replaced. `epd serve` seeds it with
	// DefaultPushTTL; a value set through set_settings wins.
	DefaultTTL time.Duration
	// RenderInterval is how often the active baseline is re-rendered.
	// Defaults to DefaultRenderInterval.
	RenderInterval time.Duration
	// Location is the server timezone templates see ({{ now }},
	// {{ .time.now }}). Defaults to UTC.
	Location *time.Location
	// SkipFsync skips fsync on state writes. Writes stay atomic against a
	// process crash but not a power cut. For tests only.
	SkipFsync bool
	// ProviderEndpoints overrides the weather upstreams (tests point them
	// at httptest servers). Zero fields use the public services.
	ProviderEndpoints providers.Endpoints
}

// Server is the display server.
type Server struct {
	core    *core
	handler http.Handler
}

// New builds a Server.
func New(opts Options) (*Server, error) {
	if opts.Panel == nil {
		return nil, errors.New("daemon: Panel is required")
	}
	if opts.Clock == nil {
		opts.Clock = clock.Real()
	}
	if opts.StateDir == "" {
		return nil, errors.New("daemon: StateDir is required")
	}
	if err := os.MkdirAll(opts.StateDir, 0o700); err != nil {
		return nil, fmt.Errorf("daemon: state dir: %w", err)
	}
	if opts.MinInterval <= 0 {
		opts.MinInterval = DefaultMinInterval
	}
	st, err := openStore(opts.StateDir, opts.Panel.Width(), opts.Panel.Height(), opts.SkipFsync)
	if err != nil {
		return nil, fmt.Errorf("daemon: state dir: %w", err)
	}
	if opts.RenderInterval <= 0 {
		opts.RenderInterval = DefaultRenderInterval
	}
	if opts.Location == nil {
		opts.Location = time.UTC
	}
	c := newCore(opts.Panel, opts.Clock, st, opts.MinInterval, opts.RenderInterval, opts.Location, opts.Refresh)
	c.defaultTTL = max(opts.DefaultTTL, 0) // restore() may override it from settings.json
	c.renderer = newRenderer(opts, c)
	reg, err := providers.Open(opts.StateDir, providers.Options{
		HTTPClient: opts.HTTPClient,
		Endpoints:  opts.ProviderEndpoints,
		Reserved:   []string{"time"},
		SkipFsync:  opts.SkipFsync,
		Logf:       logf,
	})
	if err != nil {
		logf("restore providers: %v", err)
	}
	c.providers = reg
	if err := c.restore(); err != nil {
		// Start anyway: a server that cannot restore is still useful.
		logf("%v", err)
	}
	c.applySchedule()
	c.startTicks()

	mux := http.NewServeMux()
	mountREST(mux, c)
	mountProviderREST(mux, c)
	mux.Handle(MCPPath, newMCPHandler(c))

	return &Server{core: c, handler: requireToken(opts.Token, mux)}, nil
}

// Handler serves REST under APIPrefix and MCP at MCPPath.
func (s *Server) Handler() http.Handler { return s.handler }

// Close stops the server's timers (TTL expiry, deferred panel writes).
// Persisted state is untouched; a new server on the same state directory
// picks up where this one left off.
func (s *Server) Close() { s.core.close() }
