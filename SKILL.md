---
name: epd
description: Show content on an 800x480 black-and-white e-paper display through the epd server (MCP, REST or the epd CLI). Use to push a screen, check what is showing, or author baselines, providers and schedules.
---

# epd - desk e-paper display

`epd serve` owns an **800x480, 1-bit** e-paper panel and exposes it over MCP
(Streamable HTTP at `/mcp`) and REST (`/api/v1`) on one port (default 8080).
The `epd` CLI is a REST client for the same operations.

**The screen is tiny.** A heading, a few bullets or a small table fills it.
Content taller than 480px is rejected (with the overflow in px and a
preview), never clipped. Markdown owns the whole screen: no header, date or
margins are added. Bound every list in a template (`first 8`).

Ask `get_status` for the real panel size before assuming 800x480.

## Concepts

- **Push**: a one-off screen (`show_markdown`, `show_image`). Shows until its
  `ttl` (`"10m"` or seconds) expires, then the baseline returns. Without a
  `ttl` the server `default_ttl` applies (15m unless changed); `ttl: "none"`
  keeps it until replaced. Newest push wins. Templates in a push render once.
- **Baseline**: a named template screen shown when no push is active,
  re-rendered every `render_interval` (default 15m). A failed re-render keeps
  the last good screen and shows a small "!" in the corner; `get_status`
  reports the error.
- **Provider**: named live data for templates (`weather`, `http_json`). A
  failed fetch shows in `get_status` `provider_errors` (redacted).
- **Schedule**: rules mapping days and time windows to baselines.
- The panel is redrawn at most every `min_interval` (default 30s); bursts
  collapse to the newest. `refresh`: `auto` (default), `partial`, `full`;
  `partial` still becomes a full redraw when one is due to clear ghosting
  (after `full_every` partials or `full_max_age`).

## Operations

Every MCP tool has a REST route. Bodies are JSON; PNGs are base64
(`image_png`). If the server has a token, send `Authorization: Bearer <token>`.

| MCP tool | REST | CLI |
|----------|------|-----|
| `show_markdown` {template, title, source, ttl, refresh} | `POST /screens/markdown` | `epd push [file.md\|-]` |
| `show_image` {png (base64) or url (https), dither, title, source, ttl, refresh} | `POST /screens/image` | `epd image <file\|url>` |
| `clear` {source} (blank until something else shows) | `POST /screens/clear` | `epd clear` |
| `get_status` | `GET /status` | `epd screen get` |
| `get_display` (current frame) | `GET /display` (image/png) | `epd screen get -o f.png` |
| `list_history` (last 20) | `GET /history` | `epd history` |
| `reshow` {id, ttl} | `POST /history/{id}/reshow` | `epd reshow <id>` |
| `render_preview` {template} | `POST /baselines/preview` | `epd baseline preview [file] -o f.png` |
| `save_baseline` {name, template} | `PUT /baselines/{name}` | `epd baseline save <name> [file]` |
| `activate_baseline` {name} | `POST /baselines/{name}/activate` | `epd baseline activate <name>` |
| `list_baselines` | `GET /baselines` | `epd baseline list` |
| `delete_baseline` {name} | `DELETE /baselines/{name}` | `epd baseline delete <name>` |
| `set_provider` {name, type, config, secrets} | `PUT /providers/{name}` | `epd provider set <name> --type T --config JSON\|@file --secret K=V` |
| `list_providers` | `GET /providers` | `epd provider list` |
| `get_provider_data` {name} | `GET /providers/{name}/data` | `epd provider data <name>` |
| `delete_provider` {name} | `DELETE /providers/{name}` | `epd provider delete <name>` |
| `set_schedule` {rules, default} | `PUT /schedule` | `epd schedule set [file.json]` |
| `get_schedule` | `GET /schedule` | `epd schedule get` |
| `get_settings` | `GET /settings` | `epd settings get` |
| `set_settings` {timezone, render_interval, min_interval, default_ttl, refresh{...}} | `PATCH /settings` | `epd settings set k=v ...` |

CLI connection: `--server` / `EPD_SERVER` (default `http://localhost:8080`),
`--token` / `EPD_API_TOKEN`.

Errors: 400 bad input or template error (message has the line number), 404
unknown name, 422 overflow (`overflow_px`, `preview_png`). Over MCP these
come back as tool errors with the same text.

## Workflows

- **Push something**: `show_markdown` with a short template; it clears after
  `default_ttl` (15m). Pass a longer `ttl` for things that should stay up, or
  `"none"` to pin it. Read the returned image to confirm.
- **Author a baseline**: `set_provider` -> `get_provider_data` (learn field
  names) -> `render_preview` until it looks right with `overflow_px: 0` ->
  `save_baseline` -> `activate_baseline`. Activation holds until the next
  schedule boundary.
- **Bring something back**: `list_history` -> `reshow` (stored bitmap, as it was).

## Templates

Go `text/template` producing GitHub Flavored Markdown (headings, lists,
tables, task lists, bold/italic/strikethrough, inline code).

- Functions: Sprig (no `env`/`expandenv`) plus
  - `where "field" value list` - items whose field equals value
  - `sortBy "field" list` (`"-field"` descending; missing values last; stable,
    so chain `sortBy "due" | sortBy "-priority"` for a two-key sort)
  - `groupBy "field" list` -> `[{key, items}]` in first-seen order
  - `tz "Europe/Paris" time`; `now` is server time in the server timezone
- Data: `{{ .time.now }}`, `{{ .time.timezone }}`, and each provider by
  instance name (`{{ .weather.temperature }}`). A failing provider keeps its
  last data and sets `{{ .providers.NAME.stale }}` / `.error`.
- Columns: `:::columns 1fr 2fr`, `:::col` before each column, `:::` to close.
  Add `gap=N` for the space between columns in px (default 16), e.g.
  `:::columns 256fr 543fr gap=1`.
  `:::col invert` draws that column white on black, solid down to the page
  bottom (a side panel); put widgets in it without `invert=true`.
- Images: `![alt](SRC){width=N}`. `SRC` is `icon:NAME`, `https://...`,
  `data:image/png;base64,...` or `widget:NAME?...`. Photos are dithered.
- Icons: `clear-day clear-night partly-cloudy-day partly-cloudy-night cloudy
  fog drizzle rain showers-day showers-night sleet snow thunderstorm check
  cross warning info arrow-up arrow-down arrow-left arrow-right`.
- Body text has one size. For large text use `widget:text`.

### Widgets

`![](widget:NAME?size=WxH&param=value)`; without `size`, `{width=N}` keeps
the default aspect. Every widget takes `invert=true` (white on a black block).
Wider than its column, a widget scales down to fit.

| Widget | Default size | Params |
|--------|-------------|--------|
| `calendar` (month grid, today highlighted) | 260x220 | `start=sunday\|monday` |
| `clock` (time + date) | 260x120 | `format=12h\|24h` |
| `date` (weekday, big day, month year) | 240x220 | |
| `text` (message as large as fits, wrapped) | 760x300 | `text=` (use `{{ urlquery $msg }}`), `bold=false` |
| `weather` (current conditions card) | 300x150 | `provider=NAME` (default `weather`); `location=false` hides the city. Taller than 0.6x its width, the card stays on top and the "last updated" footer pins to the bottom |

## Providers

Secrets are write-only (shown only as `"set"`); reference them in config
strings as `${secrets.NAME}`. Omitted secrets are kept on update; an empty
value deletes one.

- `weather`: `{location ("Chicago", a ZIP, or "lat,lon"), country, units
  (metric|imperial), backend (open-meteo default, no key | openweathermap +
  secret api_key), language, days (1-5), cache_ttl}`. Fields: temperature,
  feels_like, high, low, humidity, wind_speed, wind_direction, conditions,
  icon (an `icon:` name), is_day, units, sunrise, sunset, location,
  updated_at, daily[{date, high, low, icon, conditions, precip_probability}].
- `http_json`: `{url, method, headers, body, cache_ttl (default 5m)}`. The
  decoded JSON as-is, e.g. headers `{"Authorization": "Bearer ${secrets.token}"}`.

## Schedule and settings

```json
{"rules": [{"baseline": "focus", "days": ["mon","tue","wed","thu","fri"], "start": "09:00", "end": "17:00"}],
 "default": "away"}
```

First matching rule wins, else `default`. `end` is exclusive, `24:00` is
allowed, `end` before `start` wraps past midnight, no `days` = every day.
Settings: `timezone` (IANA), `render_interval` (>= 1m), `min_interval`,
`default_ttl` (push lifetime when no `ttl` is given; `0`/`"none"` = until replaced),
`refresh` {`partial_max_area` (0-1], `full_every`, `full_max_age`}.

## Examples

`examples/baselines/` in the repo: `tasks-weather-calendar` (Tududi tasks
via `http_json`, weather, big date), `notice`, `clock-weather`. Each has
provider files, a template and install steps.
