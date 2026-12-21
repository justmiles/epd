# AGENTS.md - `epd` project guide

`epd` is a display server for a Waveshare 7.5" e-paper panel on a Raspberry
Pi. `epd serve` is the only process that touches the hardware; it serves
REST (`/api/v1`) and MCP (`/mcp`) on one HTTP port. Every other `epd`
command is a REST client (`--server`/`EPD_SERVER`, `--token`/`EPD_API_TOKEN`).

**The panel is 800x480, 1-bit.** Every screen, example and test fixture must
fit it: short headings, a few bullets, small tables, bounded lists.
Overflow is rejected, never clipped.

- Using the display (tools, endpoints, CLI, template syntax, widgets,
  providers, schedule, settings): `SKILL.md`. It is the single reference;
  update it with any user-visible change.
- Humans, install and v1 migration: `README.md`.
- Example baselines: `examples/baselines/<name>/` (provider JSON, `template.md`, README).

## Layout

```
main.go                 cmd.Execute
cmd/                    cobra: serve (hardware + server) and the REST client commands
lib/daemon/             the server: core operations, REST + MCP adapters, screen manager, store
lib/daemon/daemontest/  in-process test harness (fake panel, fake clock, temp state dir)
lib/client/             REST client used by cmd/
lib/render/             template output -> 1-bit frame (images, overflow, error marker)
lib/md-png/             goldmark GFM -> PNG, columns block
lib/tmpl/               Go text/template + Sprig + where/sortBy/groupBy/tz
lib/providers/          provider registry, secrets, http_json, weather backends
lib/widgets/            widget: images (calendar, clock, date, text, weather)
lib/icons/              bundled 1-bit icon set (icon:NAME)
lib/panel/, lib/epd7in5v2/  panel interface, fake, and the 7in5v2 driver
examples/baselines/     example baselines + their install-and-render test
packaging/              systemd unit, /etc/default/epd, deb scripts
```

## Build and test

```bash
devbox shell                       # pinned Go toolchain
make build                         # go build -o epd .
CGO_ENABLED=0 go build ./... && go vet ./... && go test ./...   # or: make test
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6 go build -o /dev/null .   # Pi Zero target
```

Releases: add an entry to `CHANGELOG.md`, tag `vX.Y.Z` on `master`, push the
tag, then publish with goreleaser from a clean tree:
`CGO_ENABLED=0 goreleaser release --clean` with only `GITHUB_TOKEN` set (unset
`GITEA_TOKEN`/`GITLAB_TOKEN`; goreleaser refuses multiple tokens). `.drone.yml`
would do the same on `v*` tags, but the repo is not activated in Drone, so CI
does not publish releases today. Artifacts: Linux x86_64, i386, arm64 and
armv6 tarballs, an armv6 `.deb` and checksums. The `.deb` installs the systemd unit
(`packaging/epd.service`, runs `epd serve`), `/etc/default/epd` (from
`packaging/epd.env`, mode 0600: `EPD_DEVICE`, `EPD_HTTP_PORT`,
`EPD_API_TOKEN`, `EPD_STATE_DIR`, `EPD_TIMEZONE`, plus commented tuning vars)
and creates `/var/lib/epd` (0750). Provider secrets never go in the env file;
they are set with `epd provider set ... --secret K=V`.

Golden images are regenerated only on purpose with `-update` (per package:
`lib/render -run Golden`, `lib/widgets`, `examples/baselines`). Look at every
changed PNG with an image viewer before committing; `*.actual.png` are
mismatch dumps and are gitignored.

## Server (`lib/daemon`)

`epd serve` runs the HTTP server: REST under `/api/v1` and MCP (Streamable HTTP, mark3labs/mcp-go) at `/mcp`, on `--http-port`.

- Every operation is a `core` method, implemented once; REST and MCP are thin adapters over it. Where code goes:
  - Screens, history, status, display: core methods in `core.go`/`screens.go`/`history.go`/`core_image.go`; MCP tools in `mcp.go`; REST routes in `rest.go`.
  - Baselines: `baseline.go`; MCP tools in `mcp_baselines.go`; REST routes in `rest.go`.
  - Schedule and settings: `schedule.go`, `settings.go`; MCP tools in `mcp_schedule.go`; REST routes in `rest.go`.
  - Providers: `providers.go` holds the core methods and both adapters (`mountProviderREST`, `providerMCPTools`) over `lib/providers`.
- To add an operation: a `core` method with a plain input struct, an `mcpTool` entry in the matching `mcp*.go` file, and a REST route built with `handle` / `withBody` (`rest.go`: decode the optional JSON body, call, write JSON or `writeError`). Every tool sets a routing-first description ("Use this ...") and explicit annotations: `readOnlyHint`, `destructiveHint` (false on read-only tools too) and `openWorldHint` (true when the tool can reach outside the daemon: fetches an image URL or renders a template, since templates call providers and fetch https: images; false for tools that only use stored frames, like `reshow` and `clear`). `lib/daemon/mcp_test.go` holds the expected annotations.
- Error contract: `argError` is a caller mistake (REST 400, MCP protocol error). `overflowError` is REST 422 / MCP tool error, and both carry the preview PNG. Other errors are REST 500 / MCP tool error.
- Push tools: `show_markdown` (`POST /api/v1/screens/markdown`) and `show_image` (`POST /api/v1/screens/image`, `png` base64 or `url` https, `dither` default true). Both end in `core.push`, which calls `pushLocked`, so TTL, history and coalescing apply to both. Image problems in content (`*render.ImageError`) are caller errors.
- Screen manager (`screens.go`): `c.current` is the push/clear on screen, `nil` means the baseline slot (`baselineFrame()`, blank until baselines exist). New screen-showing operations render, then call `pushLocked(rendered{...}, &screen{...}, ttl)` (records history + shows) or `showLocked` (shows without a history entry, e.g. reshow/clear). TTL (`resolveTTL`: seconds or Go duration; omitted = `c.defaultTTL`, the `default_ttl` setting; `"none"`/0 = no expiry), expiry to the baseline slot, persistence and the panel queue come with it. `writer.go` is the one serialized panel queue (minimum interval, coalesces to newest).
- Refresh mode (`writer.go`): screen-producing tools take `refresh: auto|partial|full` (parse with `parseRefresh`, set `screen.refresh`). At flush the writer diffs against the frame on the panel: `full` always wins; a full is forced (even over a `partial` hint) after `FullEvery` partials or once the last full is `FullMaxAge` old; otherwise `partial` is honoured and `auto` goes partial (`Panel.RefreshPartial` of the changed bounding box) when it covers under `PartialMaxArea` of the panel, else full. The first write after start is always full; a frame identical to the panel is not rewritten (unless `full`); a coalesced `full` hint is kept. Tuning is `daemon.Options.Refresh` (`RefreshTuning`, defaults `DefaultRefreshTuning`: 0.30, 10, 4h), stored in `c.writer.tuning` and read at each flush.
- Panel (`lib/panel`): `Refresh` (full) and `RefreshPartial(frame, region)`; the fake records `Mode` and `Region`. The 7in5v2 driver tracks full/partial init itself, widens regions to byte-aligned x, and falls back to full before its first full refresh. Its byte sequences are unit-tested against a fake bus (`lib/epd7in5v2/panel_test.go`).
- Store (`store.go`): `screen.json`, `history.json`, `frames/<sha>.png` under the state dir, all written atomically (temp + fsync + rename); `.tmp-*` debris is removed on start and unreferenced frames are GC'd. A restart restores the current screen and its remaining TTL without re-rendering.
- Templates (`pipeline.go`, `lib/tmpl`): every template-driven screen renders through `c.renderTemplate(src)` (call it without `c.mu` held): provider data, then `tmpl.Execute` (Go text/template + Sprig minus `env`/`expandenv`/`getHostByName`/crypto, plus `where`, `sortBy`, `groupBy`, `tz`; `now` is the injected clock in the server timezone, `Options.Location`, default UTC), then `c.renderer.Markdown` (images, columns). Template data is a map keyed by data source name; a provider plugs in by implementing `dataSource` (`Data(now) (any, error)`) and being registered in `c.sources` under its instance name (built-in: `time` -> `{{ .time.now }}`, `{{ .time.timezone }}`). Template errors are `templateError` (REST 400 / MCP tool error, message includes the line). `show_markdown` renders template syntax once at push time.
- Baselines (`baseline.go`): `baselines.json` holds the saved templates, the active name, the active baseline's last good frame id and its last render error. `baselineFrame()` shows the last good frame, with `render.ErrorMarker` (a "!" in the top-right corner) while the last render failed; blank when none is active. Every `RenderInterval` (default 15m) `onTick` re-renders the active baseline outside the lock and `refreshSlotLocked` writes the panel only if the slot's frame differs from the newest one queued/on the panel. Failures (template, provider, overflow) never reach the panel. `activate_baseline` takes the screen (drops a push); `setActiveLocked(name, frame)` only switches what the slot shows (for a scheduler). Deleting the active baseline leaves none active and blanks the slot. REST: `POST /baselines/preview`, `GET /baselines`, `PUT|DELETE /baselines/{name}`, `POST /baselines/{name}/activate`.
- Providers (`lib/providers`, adapted in `lib/daemon/providers.go`): `providers.Registry` owns named instances, persisted in `providers.json` (config only) and `secrets.json` (mode 0600, instance -> secret name -> value). Types register with `providers.RegisterType(name, Factory)`, where `Factory(config json.RawMessage) (Provider, error)` and `Provider` is `Fetch(ctx, Env) (any, error)` + `TTL()`; built-ins are `http_json` and `weather` (backends `open-meteo`, default, and `openweathermap`, which needs secret `api_key`). Config strings reference secrets as `${secrets.NAME}`. Data is fetched lazily at render time when the cache is older than the TTL; a failed fetch keeps the cached data and sets `{{ .providers.<name>.stale }}` / `.error` (weather also carries `stale`/`error` inline) and a render warning, never a render failure; `get_status` lists each instance whose last fetch failed under `provider_errors` (`name`, redacted `error`, `error_at`), next to the baseline's render error and the schedule's switch error. Registry locking: a per-instance `fetchMu` serializes fetches; lock order is `fetchMu` -> `Registry.mu` -> instance `mu`, and nothing takes `Registry.mu` while holding an instance `mu` (secrets and the redactor are snapshotted before the upstream call), so `List` never waits on a slow fetch. Every secret value (including URL/JSON-escaped forms) is redacted to `[redacted]` in cached data, errors and logs; summaries show set secrets as `"set"`. `reg.Get(now, name)` returns one instance's `Snapshot` (for widgets). set/delete re-render the active baseline (`rerenderActive`). REST: `GET /providers`, `PUT|DELETE /providers/{name}`, `GET /providers/{name}/data`. Weather endpoints are injectable via `Options.ProviderEndpoints`; the harness defaults them to an unreachable address and `WithProviderEndpoints` points them at httptest servers.
- Schedule (`schedule.go`, `schedule.json`): `set_schedule` (`PUT /api/v1/schedule`, body `{"rules":[{"baseline":"focus","days":["mon","tue"],"start":"09:00","end":"17:00"}],"default":"away"}`; `days` omitted = every day, `end` exclusive, `24:00` allowed, end before start wraps past midnight) and `get_schedule` (`GET /api/v1/schedule`). First matching rule wins, else the default; unknown baselines are rejected, and a baseline the schedule uses cannot be deleted. A boundary timer (`armScheduleLocked`/`onBoundary`) switches via `applySchedule` -> `setActiveLocked`, so a push stays on screen. `activate_baseline` calls `holdLocked`: a manual hold until the next boundary. `get_status.schedule` reports `current_rule` (null = default), `baseline`, `next_change`, `manual_hold`, `hold_until`, `error`. Set `schedGen++` when something invalidates an in-flight scheduled render.
- Settings (`settings.go`, `settings.json`): `get_settings` / `set_settings` (`GET|PATCH /api/v1/settings`): `timezone`, `render_interval` (>= 1m), `min_interval`, `default_ttl` (>= 0; `"none"` = 0; library default 0, `epd serve` seeds `DefaultPushTTL` = 15m), `refresh` {`partial_max_area` (0,1], `full_every` >= 1, `full_max_age` >= 1m} (live in `c.writer.tuning`); durations are Go strings or seconds. `Options` (from `epd serve --timezone/--render-interval/--min-interval/--default-ttl/--refresh-partial-max-area/--refresh-full-every/--refresh-full-max-age`, env `EPD_TIMEZONE`, `EPD_RENDER_INTERVAL`, `EPD_MIN_INTERVAL`, `EPD_DEFAULT_TTL`, `EPD_REFRESH_PARTIAL_MAX_AREA`, `EPD_REFRESH_FULL_EVERY`, `EPD_REFRESH_FULL_MAX_AGE`) seed them; only fields changed through the API are persisted, and those win on restart. A timezone change re-evaluates the schedule and re-renders the active baseline. To add a setting: a field in `settingsRecord`/`settingsView`/`settingsInput`/`settingsChange`, parse it in `parseSettings`, make it live in `applySettingsLocked`.
- Test only through the public API, using the harness in `lib/daemon/daemontest`. `h := daemontest.New(t)` gives an in-process server with a fake panel (`h.Panel`), a fake clock (`h.Clock`), a temp state dir (`h.StateDir`), and the `h.REST(...)` / `h.MCP(t)` helpers. Options: `WithToken`, `WithPanelSize`, `WithMinInterval`, `WithRenderInterval`, `WithLocation` (seed timezone), `WithStateDir` and `WithClock` (for restart tests; close the old server first with `h.Server.Close()`), and `WithHTTPClient` (point outbound fetches at an `httptest.NewTLSServer`), and `WithProviderEndpoints` (weather backends -> httptest servers).

## CLI (`cmd/`, `lib/client`)

Every command except `serve` is a REST client: global `--server`
(`EPD_SERVER`, default `http://localhost:8080`) and `--token`
(`EPD_API_TOKEN`). The command list lives in `SKILL.md` (Operations table).
To add a command:

1. Add the operation to the server first (core method, MCP tool, REST route), then a method to `lib/client`.
2. Add a `newXxxCmd(r *remote)` constructor in `cmd/client.go` and register it in `addClientCommands`. Use `r.client()`; never open the panel outside `serve` (`cmd/gpio_test.go` guards this).
3. Return errors from `RunE` (they exit non-zero); use `readInput` for file-or-stdin arguments.
4. Test the command against `daemontest` with the `newCLI` helper in `cmd/cli_test.go`.

## Renderer (`lib/render`, `lib/md-png`, `lib/icons`, `lib/widgets`)

- `render.New(opts...)` builds a `Renderer`; the daemon keeps one in `core.renderer` (built in `newRenderer` in `lib/daemon/core_image.go`). `Renderer.Markdown` renders GFM plus images and columns; `Renderer.Image` renders a full-screen PNG; `Renderer.Fetch` downloads https images (timeout, 8 MB limit, 15-minute cache).
- Markdown images: `![alt](scheme:...){width=N}`. Built-in schemes: `icon:<name>` (`lib/icons`, `icons.Names()`), `https:`, `data:`. Add a scheme with `render.WithScheme("widget", fn)`, where `fn(render.ImageRequest) (image.Image, error)` gets the parsed URL (`URL.Opaque` is the name, `URL.Query()` the parameters), `Width` and `MaxWidth`. The image is drawn as returned and the page is thresholded, so return line art as is and pass photos through `render.Dither` (`render.FitWidth` sizes them).
- Widgets (`lib/widgets`, registered as `widget:` in `newRenderer`): `![](widget:<name>?size=WxH&param=...)`. `calendar` (month grid, today in reverse video; `start=sunday|monday`, default 260x220), `clock` (time + date; `format=12h|24h`, default 260x120), `date` (weekday, large day, month year; the v1 date block; default 240x220), `text` (`text=` URL-encoded, drawn as large as fits and word-wrapped; `bold=false`; default 760x300), `weather` (card from a weather provider instance; `provider=NAME`, default `weather`, default 300x150; `location=false` hides the city; footer reads "last updated <time>" and pins to the widget bottom when the widget is taller than 0.6x its width; stale data gets a black "Stale - last updated ..." footer, no data a "Weather unavailable" card with the error). Every widget takes `invert=true` (white ink on a solid black block, applied in `Scheme` after drawing; new widgets get it free by drawing black on transparent). Separators (date rule, weather footer rule) share `rule()` in `lib/widgets/draw.go`. Calendar, clock and date use `widgets.Options.Now`, which the daemon wires to `core.now` (settings timezone). Without `size`, `{width=N}` sets the width at the default aspect; a widget wider than its column is scaled to fit. Unknown widgets, bad sizes/params and unknown providers are `*render.ImageError` (400 on push/preview, keep-last-good on baseline re-render). Widgets use the embedded Go fonts, so their goldens (`lib/widgets/testdata/golden`, `go test ./lib/widgets -update`) are machine-independent.
- Columns: `:::columns 2fr 1fr` (optional `gap=N`, px between columns, default 16), then `:::col` before each column, and a bare `:::` to close. `:::col invert` inverts that column from the top of the block to the page bottom (`invertAreas`, after the page is drawn; `render.Markdown` passes `mdpng.WithMinHeight(panel height)` so the page canvas is full height). A `:::` line inside a fenced code block in a column ends the column.
- Rendering tests go through `render.Renderer` and compare frames with goldens in `lib/render/testdata/golden`. Regenerate only on purpose with `go test ./lib/render -run Golden -update`, and look at the PNGs before committing. Markdown text uses the embedded Go fonts with full hinting (crisp stems after the 1-bit threshold), so goldens are machine-independent.

## Example baselines (`examples/baselines`)

- One directory per example: `providers/<instance>.json` (a `set_provider` body: `type`, `config`, optional `secrets`; the file name is the instance name), `template.md`, `README.md` (install via curl, CLI and MCP, and the golden image).
- `examples_test.go` installs each example exactly as its README says (PUT providers, save, activate) on the daemontest harness, with httptest upstreams for Tududi and Open-Meteo serving `testdata/*.json`, at `daemontest.Epoch` in America/Chicago, and compares the activated screen with `testdata/golden/<name>.png`. Placeholders `https://tududi.example.com` and `YOUR_TUDUDI_API_TOKEN` are swapped for the fixture server. A save rejected for overflow dumps its preview as `testdata/golden/<Test>.actual.png`.
- Keep examples free of personal hostnames, URLs and tokens: use `example.com` hosts and `YOUR_...` placeholders.
- Template variables users are meant to edit sit at the top as `{{- $name := value -}}` with a comment (e.g. `$project` in tasks-weather-calendar).

## Content guidelines

- 800x480, no chrome: the template owns every pixel. Check `render_preview` for `overflow_px: 0`.
- Bound every list (`$maxRows`, `lt $i 8`); provider data grows.
- Body text has one size (14pt); headings are only slightly larger. Big text and dense visuals come from widgets (`text`, `date`, `clock`, `calendar`, `weather`); `invert=true` gives white-on-black blocks.
- Use ASCII or icons for symbols: the panel font lacks emoji. In table cells a lone `-` renders empty; use another marker.

## Supported displays

Only `epd7in5v2` (tested on a Raspberry Pi Zero). A new model implements `lib/panel.Panel` in `lib/epd<model>/` and is selected in `openPanel` (`cmd/serve.go`); nothing above the panel assumes 800x480 (`get_status` reports the size).

---

## Agent skills

### Issue tracker

Issues and specs are tracked locally as markdown files under `.scratch/<feature>/` (gitignored, main checkout only). See `docs/agents/issue-tracker.md`.

### Triage labels

Default five-role vocabulary (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`), recorded as a `Status:` line in each issue file. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: `GLOSSARY.md` and `docs/adr/` at the repo root, created lazily. See `docs/agents/domain.md`.
