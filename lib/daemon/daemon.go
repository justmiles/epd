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

	"github.com/justmiles/epd/lib/clock"
	"github.com/justmiles/epd/lib/panel"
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
	c := &core{panel: opts.Panel, clock: opts.Clock, renderer: newRenderer(opts)}

	mux := http.NewServeMux()
	mountREST(mux, c)
	mux.Handle(MCPPath, newMCPHandler(c))

	return &Server{core: c, handler: requireToken(opts.Token, mux)}, nil
}

// Handler serves REST under APIPrefix and MCP at MCPPath.
func (s *Server) Handler() http.Handler { return s.handler }
