package cmd

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/justmiles/epd/lib/daemon"
	"github.com/justmiles/epd/lib/epd7in5v2"
	"github.com/justmiles/epd/lib/panel"
	"github.com/spf13/cobra"
)

// envDefaultFloat returns the number in the environment variable if set
// and valid, otherwise the fallback.
func envDefaultFloat(envVar string, fallback float64) float64 {
	if v := os.Getenv(envVar); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
		log.Printf("ignoring %s=%q: not a number", envVar, v)
	}
	return fallback
}

// envDefaultDuration returns the duration in the environment variable if set
// and valid, otherwise the fallback.
func envDefaultDuration(envVar string, fallback time.Duration) time.Duration {
	if v := os.Getenv(envVar); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
		log.Printf("ignoring %s=%q: not a duration", envVar, v)
	}
	return fallback
}

// newServeCmd is the only command that opens the panel hardware.
func newServeCmd() *cobra.Command {
	var (
		device         string
		httpPort       int
		apiToken       string
		stateDir       string
		timezone       string
		renderInterval time.Duration
		minInterval    time.Duration
		defaultTTL     time.Duration
		refresh        daemon.RefreshTuning
	)
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the display server: owns the panel, serves REST (/api/v1) and MCP (/mcp)",
		Long: `Run the display server. It is the only process that drives the panel.

It serves one HTTP port (--http-port) carrying a REST API under /api/v1 and
an MCP endpoint (Streamable HTTP) at /mcp, for agents, scripts and the other
epd commands:

  epd push --server http://pi:8080 notice.md`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			loc, err := time.LoadLocation(timezone)
			if err != nil {
				return fmt.Errorf("invalid --timezone %q: %v", timezone, err)
			}
			p, err := openPanel(device)
			if err != nil {
				return fmt.Errorf("initialize EPD hardware: %v", err)
			}
			srv, err := daemon.New(daemon.Options{
				Panel: p, StateDir: stateDir, Token: apiToken,
				Location: loc, RenderInterval: renderInterval, MinInterval: minInterval, Refresh: refresh,
				DefaultTTL: defaultTTL,
			})
			if err != nil {
				return fmt.Errorf("initialize server: %v", err)
			}
			httpServer := &http.Server{Addr: fmt.Sprintf(":%d", httpPort), Handler: srv.Handler()}

			sigCh := make(chan os.Signal, 1)
			signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
			drained := make(chan struct{})
			go func() {
				<-sigCh
				log.Println("Received shutdown signal")
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = httpServer.Shutdown(ctx)
				close(drained)
			}()

			auth := "open (no API token)"
			if apiToken != "" {
				auth = "bearer token required"
			}
			log.Printf("HTTP API on :%d (REST %s, MCP %s; %s; device %s; state %s)",
				httpPort, daemon.APIPrefix, daemon.MCPPath, auth, device, stateDir)
			err = httpServer.ListenAndServe()
			if err != nil && err != http.ErrServerClosed {
				srv.Close()
				return fmt.Errorf("HTTP server: %v", err)
			}
			<-drained
			srv.Close()
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVarP(&device, "device", "d", envDefault("EPD_DEVICE", "epd7in5v2"),
		"panel model (env: EPD_DEVICE)")
	f.IntVar(&httpPort, "http-port", envDefaultInt("EPD_HTTP_PORT", 8080),
		"HTTP port for the REST API (/api/v1) and MCP endpoint (/mcp) (env: EPD_HTTP_PORT)")
	f.StringVar(&apiToken, "api-token", envDefault("EPD_API_TOKEN", ""),
		"if set, every REST and MCP request must send 'Authorization: Bearer <token>' (env: EPD_API_TOKEN)")
	f.StringVar(&stateDir, "state-dir", envDefault("EPD_STATE_DIR", "/var/lib/epd"),
		"directory for persisted server state (env: EPD_STATE_DIR)")
	f.StringVar(&timezone, "timezone", envDefault("EPD_TIMEZONE", "UTC"),
		"initial server timezone (IANA name) for schedules and templates; set_settings overrides it (env: EPD_TIMEZONE)")
	f.DurationVar(&renderInterval, "render-interval",
		envDefaultDuration("EPD_RENDER_INTERVAL", daemon.DefaultRenderInterval),
		"initial re-render interval of the active baseline; set_settings overrides it (env: EPD_RENDER_INTERVAL)")
	f.DurationVar(&minInterval, "min-interval",
		envDefaultDuration("EPD_MIN_INTERVAL", daemon.DefaultMinInterval),
		"initial minimum time between panel redraws; set_settings overrides it (env: EPD_MIN_INTERVAL)")
	f.DurationVar(&defaultTTL, "default-ttl",
		envDefaultDuration("EPD_DEFAULT_TTL", daemon.DefaultPushTTL),
		"initial default TTL for pushes sent without one (0 = they stay until replaced); set_settings overrides it (env: EPD_DEFAULT_TTL)")
	d := daemon.DefaultRefreshTuning
	f.Float64Var(&refresh.PartialMaxArea, "refresh-partial-max-area",
		envDefaultFloat("EPD_REFRESH_PARTIAL_MAX_AREA", d.PartialMaxArea),
		"initial largest changed fraction of the panel refreshed partially; set_settings overrides it (env: EPD_REFRESH_PARTIAL_MAX_AREA)")
	f.IntVar(&refresh.FullEvery, "refresh-full-every",
		envDefaultInt("EPD_REFRESH_FULL_EVERY", d.FullEvery),
		"initial number of partial refreshes before a forced full one; set_settings overrides it (env: EPD_REFRESH_FULL_EVERY)")
	f.DurationVar(&refresh.FullMaxAge, "refresh-full-max-age",
		envDefaultDuration("EPD_REFRESH_FULL_MAX_AGE", d.FullMaxAge),
		"initial maximum time between full refreshes; set_settings overrides it (env: EPD_REFRESH_FULL_MAX_AGE)")
	return cmd
}

// openPanel opens and initializes the hardware panel. Only serve calls it.
func openPanel(device string) (panel.Panel, error) {
	if device != "epd7in5v2" {
		return nil, fmt.Errorf("device %s is not supported", device)
	}
	p, err := epd7in5v2.NewPanel()
	if err != nil {
		return nil, err
	}
	if err := p.Init(); err != nil {
		return nil, err
	}
	log.Printf("EPD hardware initialized (device: %s)", device)
	return p, nil
}
