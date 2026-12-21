# AGENTS.md — `epd` Project Guide

> This file is the authoritative reference for AI agents working in this repository.
> Read it in full before making any changes.

---

## What This Project Is

`epd` is a Go CLI that drives **Waveshare e-paper displays** (EPDs). It can:
- Talk directly to a locally connected display via Raspberry Pi GPIO.
- Push content to a remote display over **gRPC** (TCP `:50051`).

**Display resolution: 800 × 480 pixels.** This is very limited screen space. Always keep content short and concise. No walls of text — prefer brief summaries, small tables, or compact bullet lists.

---

## Repository Layout

```
epd/
├── main.go                   # Entry point — calls cmd.Execute()
├── cmd/                      # Cobra CLI commands
│   ├── root.go               # Global flags: --device, --initialize, --sleep, --debug
│   ├── clear.go              # epd clear
│   ├── image.go              # epd display-image
│   ├── text.go               # epd display-text
│   ├── refresh-dashboard.go  # epd refresh-dashboard
│   └── serve.go              # epd serve (gRPC daemon)
├── lib/
│   ├── dashboard/            # Dashboard image generation (header + GFM body + weather)
│   │   ├── dashboard.go      # Core rendering logic
│   │   ├── epd.go            # EPDOptions / WithEPD option
│   │   ├── openweather.go    # OpenWeatherMap API integration
│   │   ├── icons.go          # Weather icon rendering
│   │   └── utilities.go      # Image/font helpers
│   ├── display/              # Display abstraction layer
│   │   ├── display.go        # Service interface (DisplayImage, DisplayText, Clear, Sleep, Close)
│   │   ├── local.go          # LocalDisplay — GPIO via go-rpio
│   │   └── remote.go         # RemoteDisplay — gRPC client
│   ├── epd/                  # Low-level EPD device drivers
│   ├── epd7in5v2/            # Driver for the 7.5" v2 Waveshare display
│   ├── md-png/               # Markdown → PNG renderer (uses goldmark + gg)
│   ├── tududi/               # Tududi task provider (HTTP client + Markdown formatter)
│   └── server/               # gRPC server implementation
├── proto/
│   ├── epd.proto             # Protobuf service definition
│   └── epdpb/               # Generated Go protobuf/gRPC code (do not edit)
├── packaging/                # Systemd service file + Debian packaging scripts
├── devbox.json               # Devbox dev environment
├── .goreleaser.yaml          # Release pipeline (linux/amd64 + linux/armv6 + .deb)
├── .drone.yml                # CI: goreleaser on git tag push
└── Makefile                  # make build / make proto
```

---

## Architecture

```
┌──────────────────┐       gRPC (TCP :50051)       ┌──────────────────────┐
│  Client machine  │ ─────────────────────────────▶ │  Raspberry Pi        │
│  (any platform)  │                                 │  epd serve           │
│                  │                                 │  ├─ GPIO → e-Paper   │
└──────────────────┘                                 └──────────────────────┘
```

- When `--device` is a `host:port` string, the CLI auto-detects **remote mode** and communicates over gRPC.
- Otherwise it drives **local hardware** via GPIO.
- The `display.Service` interface abstracts both backends — new commands should use it rather than calling local or remote code directly.

---

## Key Abstractions

### `display.Service` interface (`lib/display/display.go`)
```go
type Service interface {
    DisplayImage(pngData []byte) error
    DisplayText(text string) error
    Clear() error
    Sleep() error
    Close() error
}
```
Use `display.IsRemote(device)` to branch between local and remote paths. `LocalDisplay` and `RemoteDisplay` both satisfy this interface.

### `dashboard.Dashboard` (`lib/dashboard/dashboard.go`)
Creates a 800×480 PNG from:
- A **header** text line (date, header text, optional weather widget)
- A **body** rendered from GitHub Flavored Markdown (goldmark)

Constructed with functional options:
```go
d, err := dashboard.NewDashboard(
    dashboard.WithWeatherAPI(&weatherAPIOptions),
)
err = d.Generate("output.png", headerText, bodyText)
```

### `newDisplayService` (`cmd/root.go` area)
Factory used by commands to obtain the correct `display.Service` (local vs. remote). Always use this; don't construct `LocalDisplay` or `RemoteDisplay` directly in command code.

---

## CLI Reference

### Global Flags

| Flag | Short | Env Var | Default | Description |
|------|-------|---------|---------|-------------|
| `--device` | `-d` | `EPD_DEVICE` | `epd7in5v2` | Device type or `host:port` for remote |
| `--initialize` | `-i` | — | `false` | Wake device from sleep before update |
| `--sleep` | `-s` | — | `false` | Put device to sleep after update |
| `--debug` | — | — | `false` | Enable debug logging |

### Commands

| Command | Description |
|---------|-------------|
| `epd clear` | Clear display to white |
| `epd display-image <path>` | Display a PNG file |
| `epd display-text <text...>` | Render and display plain text |
| `epd refresh-dashboard` | Generate and push a dashboard (header + GFM body + weather) |
| `epd serve` | Run gRPC daemon on the Raspberry Pi (`--port`, default `50051`) |

#### `refresh-dashboard` flags

| Flag | Env Var | Default | Description |
|------|---------|---------|-------------|
| `--header-text` | `EPD_HEADER_TEXT` | `""` | Header line text |
| `--body-text` | `EPD_BODY_TEXT` | `""` | Inline text **or** path to a `.md` file |
| `--weather-api-key` | `EPD_WEATHER_API_KEY` | `""` | OpenWeatherMap API key |
| `--weather-zip` | `EPD_WEATHER_ZIP` | `60601` | ZIP code |
| `--weather-country` | `EPD_WEATHER_COUNTRY` | `US` | Country code |
| `--weather-language` | `EPD_WEATHER_LANGUAGE` | `EN` | Weather language |
| `--weather-temp-unit` | `EPD_WEATHER_TEMP_UNIT` | `F` | `F` or `C` |
| `--location` | `EPD_LOCATION` | `America/Chicago` | IANA timezone for date display |
| `--preview` | — | `false` | Write `dashboard-image.png` locally; do not push to display |
| `--tududi-url` | `TUDUDI_URL` | `""` | Tududi base URL (e.g. `http://localhost:3004`) |
| `--tududi-api-token` | `TUDUDI_API_TOKEN` | `""` | Tududi API bearer token |
| `--tududi-project` | `TUDUDI_PROJECT` | `""` | Show only tasks in this project (ID or name) |
| `--tududi-max-tasks` | `TUDUDI_MAX_TASKS` | `15` | Max tasks to display |

---

## Environment Variables

| Variable | Flag equivalent | Notes |
|----------|-----------------|-------|
| `EPD_DEVICE` | `--device` | Set to `host:port` for remote mode |
| `EPD_HEADER_TEXT` | `--header-text` | |
| `EPD_BODY_TEXT` | `--body-text` | Inline text or file path |
| `EPD_WEATHER_API_KEY` | `--weather-api-key` | From openweathermap.org |
| `EPD_WEATHER_ZIP` | `--weather-zip` | |
| `EPD_WEATHER_COUNTRY` | `--weather-country` | |
| `EPD_WEATHER_LANGUAGE` | `--weather-language` | |
| `EPD_WEATHER_TEMP_UNIT` | `--weather-temp-unit` | |
| `EPD_LOCATION` | `--location` | IANA timezone string |
| `TUDUDI_URL` | `--tududi-url` | Tududi base URL |
| `TUDUDI_API_TOKEN` | `--tududi-api-token` | Bearer token from Tududi Settings → API Tokens |
| `TUDUDI_PROJECT` | `--tududi-project` | Project ID (integer) or name substring |
| `TUDUDI_MAX_TASKS` | `--tududi-max-tasks` | Defaults to 15 |

> **Dev environment**: `.envrc` (loaded by direnv/devbox) pre-sets `EPD_DEVICE` to the Tailscale IP of the Pi and a weather API key. Do not commit secrets.

---

## Agent Workflows

### Push content to the remote display

```bash
# Display a generated PNG
epd display-image --device <host>:50051 output.png

# Display a short text message
epd display-text --device <host>:50051 "Build passed ✓"

# Refresh dashboard from a Markdown file
epd refresh-dashboard --device <host>:50051 \
  --header-text "System Status" \
  --body-text /tmp/status.md
```

### Generate a Markdown dashboard and push remotely

```bash
cat > /tmp/status.md << 'EOF'
| Service | Status |
|---------|--------|
| API     | ✅ Up  |
| DB      | ✅ Up  |
| Cache   | ⚠️ Degraded |
EOF

epd refresh-dashboard \
  --device <host>:50051 \
  --header-text "System Status" \
  --body-text /tmp/status.md
```

### Preview without a physical display

```bash
epd refresh-dashboard \
  --header-text "Preview" \
  --body-text content.md \
  --preview
# Writes: dashboard-image.png in the current directory
```

### Clear the display

```bash
epd clear --device <host>:50051
```

### Push Tududi tasks to the display

```bash
# Show all active tasks from Tududi
epd refresh-dashboard \
  --device <host>:50051 \
  --header-text "Tasks" \
  --tududi-url "$TUDUDI_URL" \
  --tududi-api-token "$TUDUDI_API_TOKEN"

# Filter to a specific project by name
epd refresh-dashboard \
  --device <host>:50051 \
  --header-text "Work Tasks" \
  --tududi-url "$TUDUDI_URL" \
  --tududi-api-token "$TUDUDI_API_TOKEN" \
  --tududi-project "Work"

# --body-text takes precedence over Tududi when both are set
epd refresh-dashboard \
  --header-text "Override" \
  --body-text "Custom content" \
  --tududi-url "$TUDUDI_URL" \
  --tududi-api-token "$TUDUDI_API_TOKEN" \
  --preview
# ↑ Shows "Custom content", not Tududi tasks
```

---

## Build & Development

```bash
# Build the binary
make build          # go build -o epd .

# Regenerate protobuf/gRPC stubs (requires protoc)
make proto

# Release (CI only — triggered on git tag v*)
# Uses goreleaser: produces linux/amd64 tar.gz, linux/armv6 tar.gz, and .deb
```

### Dev Environment (devbox)

```bash
devbox shell        # Activates the pinned Go toolchain
```

`devbox.json` pins all tooling versions. Use devbox rather than system Go to ensure reproducibility.

### v2 server (`lib/daemon`)

`epd serve` also runs the v2 HTTP server: REST under `/api/v1` and MCP (Streamable HTTP, mark3labs/mcp-go) at `/mcp`, on `--http-port`.

- `lib/daemon/core.go` holds every operation once. `rest.go` and `mcp.go` are thin adapters over it. To add an operation: add a `core` method with a plain input struct, an `mcpTool` entry in `mcp.go` (routing-first description, read-only/destructive annotations), and a REST route in `rest.go`.
- Error contract: `argError` is a caller mistake (REST 400, MCP protocol error). `overflowError` is REST 422 / MCP tool error, and both carry the preview PNG. Other errors are REST 500 / MCP tool error.
- Push tools: `show_markdown` (`POST /api/v1/screens/markdown`) and `show_image` (`POST /api/v1/screens/image`, `png` base64 or `url` https, `dither` default true). Both end in `core.push`, which calls `pushLocked`, so TTL, history and coalescing apply to both. Image problems in content (`*render.ImageError`) are caller errors.
- Screen manager (`screens.go`): `c.current` is the push/clear on screen, `nil` means the baseline slot (`baselineFrame()`, blank until baselines exist). New screen-showing operations render, then call `pushLocked(rendered{...}, &screen{...}, ttl)` (records history + shows) or `showLocked` (shows without a history entry, e.g. reshow/clear). TTL (`parseTTL`: seconds or Go duration), expiry to the baseline slot, persistence and the panel queue come with it. `writer.go` is the one serialized panel queue (minimum interval, coalesces to newest).
- Refresh mode (`writer.go`): screen-producing tools take `refresh: auto|partial|full` (parse with `parseRefresh`, set `screen.refresh`). At flush the writer diffs against the frame on the panel: explicit hints win; `auto` goes partial (`Panel.RefreshPartial` of the changed bounding box) when it covers under `PartialMaxArea` of the panel, else full; a full is forced after `FullEvery` partials or once the last full is `FullMaxAge` old. The first write after start is always full; a frame identical to the panel is not rewritten (unless `full`); a coalesced `full` hint is kept. Tuning is `daemon.Options.Refresh` (`RefreshTuning`, defaults `DefaultRefreshTuning`: 0.30, 10, 4h), stored in `c.writer.tuning` and read at each flush.
- Panel (`lib/panel`): `Refresh` (full) and `RefreshPartial(frame, region)`; the fake records `Mode` and `Region`. The 7in5v2 driver tracks full/partial init itself, widens regions to byte-aligned x, and falls back to full before its first full refresh. Its byte sequences are unit-tested against a fake bus (`lib/epd7in5v2/panel_test.go`).
- Store (`store.go`): `screen.json`, `history.json`, `frames/<sha>.png` under the state dir, all written atomically (temp + fsync + rename); `.tmp-*` debris is removed on start and unreferenced frames are GC'd. A restart restores the current screen and its remaining TTL without re-rendering.
- Templates (`pipeline.go`, `lib/tmpl`): every template-driven screen renders through `c.renderTemplate(src)` (call it without `c.mu` held): provider data, then `tmpl.Execute` (Go text/template + Sprig minus `env`/`expandenv`/`getHostByName`/crypto, plus `where`, `sortBy`, `groupBy`, `tz`; `now` is the injected clock in the server timezone, `Options.Location`, default UTC), then `c.renderer.Markdown` (images, columns). Template data is a map keyed by data source name; a provider plugs in by implementing `dataSource` (`Data(now) (any, error)`) and being registered in `c.sources` under its instance name (built-in: `time` -> `{{ .time.now }}`, `{{ .time.timezone }}`). Template errors are `templateError` (REST 400 / MCP tool error, message includes the line). `show_markdown` renders template syntax once at push time.
- Baselines (`baseline.go`): `baselines.json` holds the saved templates, the active name, the active baseline's last good frame id and its last render error. `baselineFrame()` shows the last good frame, with `render.ErrorMarker` (a "!" in the top-right corner) while the last render failed; blank when none is active. Every `RenderInterval` (default 15m) `onTick` re-renders the active baseline outside the lock and `refreshSlotLocked` writes the panel only if the slot's frame differs from the newest one queued/on the panel. Failures (template, provider, overflow) never reach the panel. `activate_baseline` takes the screen (drops a push); `setActiveLocked(name, frame)` only switches what the slot shows (for a scheduler). Deleting the active baseline leaves none active and blanks the slot. REST: `POST /baselines/preview`, `GET /baselines`, `PUT|DELETE /baselines/{name}`, `POST /baselines/{name}/activate`.
- Providers (`lib/providers`, adapted in `lib/daemon/providers.go`): `providers.Registry` owns named instances, persisted in `providers.json` (config only) and `secrets.json` (mode 0600, instance -> secret name -> value). Types register with `providers.RegisterType(name, Factory)`, where `Factory(config json.RawMessage) (Provider, error)` and `Provider` is `Fetch(ctx, Env) (any, error)` + `TTL()`; built-ins are `http_json` and `weather` (backends `open-meteo`, default, and `openweathermap`, which needs secret `api_key`). Config strings reference secrets as `${secrets.NAME}`. Data is fetched lazily at render time when the cache is older than the TTL; a failed fetch keeps the cached data and sets `{{ .providers.<name>.stale }}` / `.error` (weather also carries `stale`/`error` inline) and a render warning, never a render failure. Every secret value (including URL/JSON-escaped forms) is redacted to `[redacted]` in cached data, errors and logs; summaries show set secrets as `"set"`. `reg.Get(now, name)` returns one instance's `Snapshot` (for widgets). set/delete re-render the active baseline (`rerenderActive`). REST: `GET /providers`, `PUT|DELETE /providers/{name}`, `GET /providers/{name}/data`. Weather endpoints are injectable via `Options.ProviderEndpoints`; the harness defaults them to an unreachable address and `WithProviderEndpoints` points them at httptest servers.
- Schedule (`schedule.go`, `schedule.json`): `set_schedule` (`PUT /api/v1/schedule`, body `{"rules":[{"baseline":"focus","days":["mon","tue"],"start":"09:00","end":"17:00"}],"default":"away"}`; `days` omitted = every day, `end` exclusive, `24:00` allowed, end before start wraps past midnight) and `get_schedule` (`GET /api/v1/schedule`). First matching rule wins, else the default; unknown baselines are rejected, and a baseline the schedule uses cannot be deleted. A boundary timer (`armScheduleLocked`/`onBoundary`) switches via `applySchedule` -> `setActiveLocked`, so a push stays on screen. `activate_baseline` calls `holdLocked`: a manual hold until the next boundary. `get_status.schedule` reports `current_rule` (null = default), `baseline`, `next_change`, `manual_hold`, `hold_until`, `error`. Set `schedGen++` when something invalidates an in-flight scheduled render.
- Settings (`settings.go`, `settings.json`): `get_settings` / `set_settings` (`GET|PATCH /api/v1/settings`): `timezone`, `render_interval` (>= 1m), `min_interval`, `refresh` {`partial_max_area` (0,1], `full_every` >= 1, `full_max_age` >= 1m} (live in `c.writer.tuning`); durations are Go strings or seconds. `Options` (from `epd serve --timezone/--render-interval/--min-interval/--refresh-partial-max-area/--refresh-full-every/--refresh-full-max-age`, env `EPD_TIMEZONE`, `EPD_RENDER_INTERVAL`, `EPD_MIN_INTERVAL`, `EPD_REFRESH_PARTIAL_MAX_AREA`, `EPD_REFRESH_FULL_EVERY`, `EPD_REFRESH_FULL_MAX_AGE`) seed them; only fields changed through the API are persisted, and those win on restart. A timezone change re-evaluates the schedule and re-renders the active baseline. To add a setting: a field in `settingsRecord`/`settingsView`/`settingsInput`/`settingsChange`, parse it in `parseSettings`, make it live in `applySettingsLocked`.
- Test only through the public API, using the harness in `lib/daemon/daemontest`. `h := daemontest.New(t)` gives an in-process server with a fake panel (`h.Panel`), a fake clock (`h.Clock`), a temp state dir (`h.StateDir`), and the `h.REST(...)` / `h.MCP(t)` helpers. Options: `WithToken`, `WithPanelSize`, `WithMinInterval`, `WithRenderInterval`, `WithLocation` (seed timezone), `WithStateDir` and `WithClock` (for restart tests; close the old server first with `h.Server.Close()`), and `WithHTTPClient` (point outbound fetches at an `httptest.NewTLSServer`), and `WithProviderEndpoints` (weather backends -> httptest servers).

### v2 renderer (`lib/render`, `lib/md-png`, `lib/icons`)

- `render.New(opts...)` builds a `Renderer`; the daemon keeps one in `core.renderer` (built in `newRenderer` in `lib/daemon/core_image.go`). `Renderer.Markdown` renders GFM plus images and columns; `Renderer.Image` renders a full-screen PNG; `Renderer.Fetch` downloads https images (timeout, 8 MB limit, 15-minute cache).
- Markdown images: `![alt](scheme:...){width=N}`. Built-in schemes: `icon:<name>` (`lib/icons`, `icons.Names()`), `https:`, `data:`. Add a scheme with `render.WithScheme("widget", fn)`, where `fn(render.ImageRequest) (image.Image, error)` gets the parsed URL (`URL.Opaque` is the name, `URL.Query()` the parameters), `Width` and `MaxWidth`. The image is drawn as returned and the page is thresholded, so return line art as is and pass photos through `render.Dither` (`render.FitWidth` sizes them).
- Widgets (`lib/widgets`, registered as `widget:` in `newRenderer`): `![](widget:<name>?size=WxH&param=...)`. `calendar` (month grid, today in reverse video; `start=sunday|monday`, default 260x220), `clock` (time + date; `format=12h|24h`, default 260x120), `weather` (card from a weather provider instance; `provider=NAME`, default `weather`, default 300x150; stale data gets a black "Stale - updated ..." footer, no data a "Weather unavailable" card with the error). Calendar and clock use `widgets.Options.Now`, which the daemon wires to `core.now` (settings timezone). Without `size`, `{width=N}` sets the width at the default aspect; a widget wider than its column is scaled to fit. Unknown widgets, bad sizes/params and unknown providers are `*render.ImageError` (400 on push/preview, keep-last-good on baseline re-render). Widgets use the embedded Go fonts, so their goldens (`lib/widgets/testdata/golden`, `go test ./lib/widgets -update`) are machine-independent.
- Columns: `:::columns 2fr 1fr`, then `:::col` before each column, and a bare `:::` to close. A `:::` line inside a fenced code block in a column ends the column.
- Rendering tests go through `render.Renderer` and compare frames with goldens in `lib/render/testdata/golden`. Regenerate only on purpose with `go test ./lib/render -run Golden -update`, and look at the PNGs before committing. Text in goldens uses whatever system fonts the test machine has (none in the dev container, so the gg fallback face), so text-bearing goldens can differ on a machine with DejaVu installed.

---

## Adding a New Command

1. Create `cmd/<name>.go` in the `cmd` package.
2. Register it in `init()` via `rootCmd.AddCommand(myCmd)`.
3. Use `newDisplayService(device, initialize)` to get a `display.Service`.
4. Use `resolveTextOrFile(s)` if your command accepts text-or-file inputs.
5. Respect the global `--sleep` flag: call `svc.Sleep()` when `sleep == true`.
6. Keep displayed content within **800 × 480 px**. Test with `--preview`.

---

## Adding a New Display Driver

1. Implement the hardware driver in `lib/epd<model>/`.
2. Register it in `lib/display/local.go` (the device-type switch).
3. Add the model to the **Supported Displays** table in `README.md` and `SKILL.md`.
4. Update `TODO.md` device compatibility table.

---

## Content Guidelines

- **Screen size**: 800 × 480 px — very limited real estate.
- **Body text**: Prefer compact Markdown. GitHub Flavored Markdown is fully supported (tables, task lists, bold, italic, strikethrough, inline code).
- **Header text**: Single short line — used as the dashboard title alongside the date.
- **No images in body**: The body renderer converts Markdown to a rasterized PNG; embed icons via the weather widget, not arbitrary images.
- **Weather widget**: Requires a valid `EPD_WEATHER_API_KEY`. Omit the flag to disable it.

---

## Supported Displays

| Model | Status | Notes |
|-------|:------:|-------|
| `epd7in5v2` | ✅ Tested | Primary dev device (Raspberry Pi Zero) |
| `epd4in2` | Planned | Awaiting hardware |
| `epd2in13` | Planned | Compact layout needed |

---

## Release Process

Releases are automated via **Drone CI** (`.drone.yml`) on `v*` tag pushes:
- `goreleaser release --clean` builds all targets defined in `.goreleaser.yaml`.
- Artifacts: `epd_Linux_x86_64.tar.gz`, `epd_Linux_armv6.tar.gz`, `epd_<version>_linux_armv6.deb`.
- The `.deb` installs a systemd service (`/etc/systemd/system/epd.service`) and an environment file (`/etc/default/epd`).

---

## Agent skills

### Issue tracker

Issues and specs are tracked locally as markdown files under `.scratch/<feature>/` (gitignored, main checkout only). See `docs/agents/issue-tracker.md`.

### Triage labels

Default five-role vocabulary (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`), recorded as a `Status:` line in each issue file. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: `GLOSSARY.md` and `docs/adr/` at the repo root, created lazily. See `docs/agents/domain.md`.
