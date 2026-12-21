# Changelog

All notable changes to this project are documented here. Versions follow
[Semantic Versioning](https://semver.org/). Releases before 2.0.0 are listed
on the [GitHub releases page](https://github.com/justmiles/epd/releases).

## [2.1.0] - 2026-12-21

### Added

- **Default TTL for pushes**: a push or reshow sent without a `ttl` now
  clears itself after the server's `default_ttl` (15 minutes) and the
  baseline returns. Good for one-time messages and notes from a call.
  Change it with `set_settings default_ttl` (persists), or seed it with
  `epd serve --default-ttl` / `EPD_DEFAULT_TTL`.
- `ttl: "none"` (or `0`) keeps a push until it is replaced.

### Changed

- **Behaviour change:** in 2.0.0 a push without a `ttl` stayed until
  replaced. To keep that, set `default_ttl` to `0` (or
  `EPD_DEFAULT_TTL=0`), or send `ttl: "none"` on the pushes that should stay.
- `ttl: 0` is now accepted and means "no expiry" instead of being rejected.

## [2.0.0] - 2026-12-21

v2 turns `epd` from a single-purpose dashboard into a generic display server
that AI agents (over MCP) and scripts (over REST) can drive. The v1 dashboard
is no longer built in; it ships as an example baseline instead.

### Added

- **HTTP server** in `epd serve`: MCP (Streamable HTTP) at `/mcp` and a REST
  API under `/api/v1`, on one port (`EPD_HTTP_PORT`, default 8080), backed
  by one implementation. Optional bearer token (`EPD_API_TOKEN`).
- **Pushes**: `show_markdown` and `show_image` with an optional TTL. The
  newest push wins, pushes inside the minimum interval (default 30s) are
  coalesced, and an expired push returns to the active baseline. Content
  taller than the panel is rejected with the overflow in pixels.
- **History**: the last 20 screens, with `list_history` and `reshow`.
- **Baselines**: named default screens written as Go templates that produce
  Markdown (Sprig functions plus `where`, `sortBy`, `groupBy`, `tz`).
  Preview, save, activate, list and delete. The active baseline re-renders
  on an interval and only redraws the panel when the image changed. A failed
  re-render keeps the last good screen and shows a small "!" marker.
- **Schedule**: ordered rules map days and time windows to baselines; a
  manual activation holds until the next rule boundary.
- **Settings** API: timezone, re-render interval, minimum push interval and
  refresh tuning, seeded from environment variables.
- **Providers** for live template data: `http_json` (any JSON API, headers
  can reference secrets) and `weather` (Open-Meteo by default with no API
  key, or OpenWeatherMap), with caching and stale-data fallback.
- **Secrets**: write-only through the API, stored in a 0600 file and
  redacted on every read path.
- **Rendering**: columns blocks (`:::columns 2fr 1fr gap=N`,
  `:::col invert`), Markdown images from `icon:`, `https:`, `data:` and
  `widget:` sources, Floyd-Steinberg dithering for photos, and embedded Go
  fonts so output is the same on every machine.
- **Widgets**: `calendar`, `clock`, `date`, `text` and `weather`, all with
  `invert=true`. The weather widget takes `location=false` and pins its
  "last updated" footer to the bottom when sized taller than its card.
- **Partial refresh** on the 7in5 V2 panel: `refresh: auto|partial|full`.
  `auto` refreshes only the changed region when it is small, and a full
  refresh is forced after N partials or a maximum age to clear ghosting.
- **Example baselines** in `examples/baselines`: `tasks-weather-calendar`
  (the v1 dashboard rebuilt from providers and widgets), `notice` and
  `clock-weather`.
- `get_status` reports panel size, schedule state, render errors and
  provider errors.

### Changed

- **Breaking:** the CLI is a REST client of `epd serve` (`--server` /
  `EPD_SERVER`, `--token` / `EPD_API_TOKEN`) with `push`, `image`, `clear`,
  `screen get`, `history`, `reshow`, `baseline`, `provider`, `schedule` and
  `settings` commands. Only `epd serve` touches the hardware.
- **Breaking:** `/etc/default/epd` now holds `EPD_DEVICE`, `EPD_HTTP_PORT`,
  `EPD_API_TOKEN`, `EPD_STATE_DIR` and `EPD_TIMEZONE`. API keys and tokens
  move into provider secrets. The file is installed with mode 0600, and the
  package creates `/var/lib/epd`.
- The systemd unit runs `/usr/bin/epd serve`.
- The 7in5 V2 driver now writes the panel's old-image register, clears
  correctly, adds the booster soft-start and sends each buffer in one SPI
  transfer.
- Upgraded goldmark from v1.1.32 to v1.8.7. Table header rows now render.

### Removed

- **Breaking:** the gRPC server and protobuf definitions, remote mode via
  `--device host:port`, and port 50051.
- **Breaking:** `refresh-dashboard`, `display-image` and `display-text`, the
  `--initialize`, `--sleep` and `--debug` flags, and the built-in dashboard,
  Tududi and OpenWeatherMap code with their `EPD_*` / `TUDUDI_*` variables.

### Upgrading from 1.x

See [Upgrading from v1](README.md#upgrading-from-v1) in the README.

[2.1.0]: https://github.com/justmiles/epd/releases/tag/v2.1.0
[2.0.0]: https://github.com/justmiles/epd/releases/tag/v2.0.0
