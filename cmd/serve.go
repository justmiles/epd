package cmd

import (
	"context"
	"fmt"
	"image"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/justmiles/epd/lib/daemon"
	"github.com/justmiles/epd/lib/display"
	"github.com/justmiles/epd/lib/epd7in5v2"
	"github.com/justmiles/epd/lib/panel"
	"github.com/justmiles/epd/lib/server"
	pb "github.com/justmiles/epd/proto/epdpb"
	"github.com/spf13/cobra"
	"google.golang.org/grpc"
)

var (
	servePort                int
	httpPort                 int
	apiToken                 string
	stateDir                 string
	refreshDashboardInterval time.Duration
	serveTimezone            string
	serveRenderInterval      time.Duration
	serveMinInterval         time.Duration
	serveRefresh             daemon.RefreshTuning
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

func init() {
	rootCmd.AddCommand(serveCmd)
	serveCmd.PersistentFlags().IntVar(&servePort, "port", 50051, "gRPC server port")
	serveCmd.PersistentFlags().IntVar(&httpPort, "http-port", envDefaultInt("EPD_HTTP_PORT", 8080),
		"HTTP port for the REST API (/api/v1) and MCP endpoint (/mcp) (env: EPD_HTTP_PORT)")
	serveCmd.PersistentFlags().StringVar(&apiToken, "api-token", envDefault("EPD_API_TOKEN", ""),
		"if set, every REST and MCP request must send 'Authorization: Bearer <token>' (env: EPD_API_TOKEN)")
	serveCmd.PersistentFlags().StringVar(&stateDir, "state-dir", envDefault("EPD_STATE_DIR", "/var/lib/epd"),
		"directory for persisted server state (env: EPD_STATE_DIR)")
	serveCmd.PersistentFlags().StringVar(&serveTimezone, "timezone", envDefault("EPD_TIMEZONE", "UTC"),
		"initial server timezone (IANA name) for schedules and templates; set_settings overrides it (env: EPD_TIMEZONE)")
	serveCmd.PersistentFlags().DurationVar(&serveRenderInterval, "render-interval",
		envDefaultDuration("EPD_RENDER_INTERVAL", daemon.DefaultRenderInterval),
		"initial re-render interval of the active baseline; set_settings overrides it (env: EPD_RENDER_INTERVAL)")
	serveCmd.PersistentFlags().DurationVar(&serveMinInterval, "min-interval",
		envDefaultDuration("EPD_MIN_INTERVAL", daemon.DefaultMinInterval),
		"initial minimum time between panel redraws; set_settings overrides it (env: EPD_MIN_INTERVAL)")
	d := daemon.DefaultRefreshTuning
	serveCmd.PersistentFlags().Float64Var(&serveRefresh.PartialMaxArea, "refresh-partial-max-area",
		envDefaultFloat("EPD_REFRESH_PARTIAL_MAX_AREA", d.PartialMaxArea),
		"initial largest changed fraction of the panel refreshed partially; set_settings overrides it (env: EPD_REFRESH_PARTIAL_MAX_AREA)")
	serveCmd.PersistentFlags().IntVar(&serveRefresh.FullEvery, "refresh-full-every",
		envDefaultInt("EPD_REFRESH_FULL_EVERY", d.FullEvery),
		"initial number of partial refreshes before a forced full one; set_settings overrides it (env: EPD_REFRESH_FULL_EVERY)")
	serveCmd.PersistentFlags().DurationVar(&serveRefresh.FullMaxAge, "refresh-full-max-age",
		envDefaultDuration("EPD_REFRESH_FULL_MAX_AGE", d.FullMaxAge),
		"initial maximum time between full refreshes; set_settings overrides it (env: EPD_REFRESH_FULL_MAX_AGE)")
	serveCmd.PersistentFlags().DurationVar(&refreshDashboardInterval, "refresh-dashboard-interval", 0,
		"automatically refresh the dashboard at this interval (e.g. 5m, 1h); requires Tududi or --body-text flags")
	// Register dashboard content flags so the scheduled refresh can be configured
	// via the same flags/env-vars as refresh-dashboard.
	registerDashboardRefreshFlags(serveCmd)
}

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Run as a daemon, exposing the EPD over gRPC",
	Long: `Run the EPD as a daemon process that listens for gRPC requests.
Other machines can then use the display-image and display-text commands
with --device host:port to push content to this display remotely.

It also serves an HTTP port (--http-port) carrying a REST API under /api/v1
and an MCP endpoint (Streamable HTTP) at /mcp, for agents and scripts:

  curl -X POST localhost:8080/api/v1/screens/markdown \
       -d '{"template":"# Build passed","title":"CI"}'

Pass --refresh-dashboard-interval to also refresh the dashboard on a schedule:

  epd serve --refresh-dashboard-interval 5m \
            --tududi-url http://localhost:3004 \
            --tududi-api-token $TOKEN`,
	Run: func(cmd *cobra.Command, args []string) {

		// One panel, shared (serialized) by the gRPC server and the v2 HTTP
		// server. Uses the root --device flag for the hardware type.
		p, err := openPanel(device)
		if err != nil {
			log.Fatalf("Failed to initialize EPD hardware: %v", err)
		}
		epdServer := server.NewEPDServerWithDisplay(display.NewLocalDisplayWithPanel(p))

		loc, err := time.LoadLocation(serveTimezone)
		if err != nil {
			log.Fatalf("Invalid --timezone %q: %v", serveTimezone, err)
		}
		v2, err := daemon.New(daemon.Options{
			Panel: p, StateDir: stateDir, Token: apiToken,
			Location: loc, RenderInterval: serveRenderInterval, MinInterval: serveMinInterval, Refresh: serveRefresh,
		})
		if err != nil {
			log.Fatalf("Failed to initialize HTTP server: %v", err)
		}
		httpServer := &http.Server{Addr: fmt.Sprintf(":%d", httpPort), Handler: v2.Handler()}
		go func() {
			auth := "open (no API token)"
			if apiToken != "" {
				auth = "bearer token required"
			}
			log.Printf("HTTP API on :%d (REST %s, MCP %s; %s)", httpPort, daemon.APIPrefix, daemon.MCPPath, auth)
			if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Fatalf("HTTP server error: %v", err)
			}
		}()

		lis, err := net.Listen("tcp", fmt.Sprintf(":%d", servePort))
		if err != nil {
			log.Fatalf("Failed to listen on port %d: %v", servePort, err)
		}

		grpcServer := grpc.NewServer()
		pb.RegisterEPDServiceServer(grpcServer, epdServer)

		// Graceful shutdown
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		go func() {
			<-sigCh
			log.Println("Received shutdown signal")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = httpServer.Shutdown(ctx)
			v2.Close()
			epdServer.Shutdown()
			grpcServer.GracefulStop()
		}()

		// Scheduled dashboard refresh — connects back via loopback gRPC so that
		// all display access is serialized through the server.
		if refreshDashboardInterval > 0 {
			go func() {
				localAddr := fmt.Sprintf("localhost:%d", servePort)
				log.Printf("Dashboard refresh enabled every %s (connecting to %s)", refreshDashboardInterval, localAddr)

				// Retry connecting until the gRPC server is ready
				var svc *display.RemoteDisplay
				for attempts := 0; attempts < 10; attempts++ {
					time.Sleep(500 * time.Millisecond)
					svc, err = display.NewRemoteDisplay(localAddr)
					if err == nil {
						break
					}
					log.Printf("Dashboard refresh: waiting for gRPC server... (%v)", err)
				}
				if svc == nil {
					log.Printf("Dashboard refresh: could not connect to local gRPC server, skipping")
					return
				}
				defer svc.Close()

				do := func() {
					log.Printf("Refreshing dashboard...")
					if err := runDashboardRefresh(svc); err != nil {
						log.Printf("Dashboard refresh error: %v", err)
					}
				}

				do() // run once immediately on start
				ticker := time.NewTicker(refreshDashboardInterval)
				defer ticker.Stop()
				for range ticker.C {
					do()
				}
			}()
		}

		log.Printf("EPD daemon listening on :%d (device: %s)", servePort, device)
		if err := grpcServer.Serve(lis); err != nil {
			log.Fatalf("gRPC server error: %v", err)
		}
	},
}

// openPanel opens and initializes the hardware panel, wrapped so the gRPC
// and HTTP servers never drive it concurrently.
func openPanel(device string) (panel.Panel, error) {
	if device != "epd7in5v2" {
		return nil, fmt.Errorf("device %s is not supported", device)
	}
	hw, err := epd7in5v2.NewPanel()
	if err != nil {
		return nil, err
	}
	p := &lockedPanel{p: hw}
	if err := p.Init(); err != nil {
		return nil, err
	}
	log.Printf("EPD hardware initialized (device: %s)", device)
	return p, nil
}

// lockedPanel serializes all panel operations. Removed with gRPC in ticket 10.
type lockedPanel struct {
	mu sync.Mutex
	p  panel.Panel
}

func (l *lockedPanel) Width() int  { return l.p.Width() }
func (l *lockedPanel) Height() int { return l.p.Height() }
func (l *lockedPanel) Init() error { l.mu.Lock(); defer l.mu.Unlock(); return l.p.Init() }
func (l *lockedPanel) Clear() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.p.Clear()
}
func (l *lockedPanel) Sleep() error { l.mu.Lock(); defer l.mu.Unlock(); return l.p.Sleep() }
func (l *lockedPanel) Refresh(f *panel.Frame) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.p.Refresh(f)
}
func (l *lockedPanel) RefreshPartial(f *panel.Frame, r image.Rectangle) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.p.RefreshPartial(f, r)
}
