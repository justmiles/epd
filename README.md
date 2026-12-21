# epd - e-paper display server

`epd serve` turns a Waveshare 7.5" e-paper panel (800x480, black and white)
on a Raspberry Pi into a display that AI agents and scripts can drive:

- **MCP** (Streamable HTTP) at `http://HOST:8080/mcp` - connect an agent with just the URL.
- **REST** at `http://HOST:8080/api/v1` - the same operations for curl, cron or any language.
- **CLI** - `epd push`, `epd baseline ...`, `epd provider ...` against the REST API.

Agents push one-off screens (Markdown or PNG). A push clears itself after its
TTL (15 minutes by default) so one-time messages and call notes do not linger. When
nothing is pushed, the active **baseline** shows: a named Markdown template
fed by **providers** (weather, any JSON API), re-rendered on an interval and
switched by a **schedule**. The server rejects content that does not fit,
keeps the last good screen when something fails, and picks partial or full
refreshes.

![tasks-weather-calendar example](examples/baselines/testdata/golden/tasks-weather-calendar.png)

Full reference (every tool, endpoint, template function, widget and
provider): [SKILL.md](SKILL.md). Give that file to your agent.

## Install

Download from [Releases](https://github.com/justmiles/epd/releases):
`epd_<version>_linux_armv6.deb` for the Pi (systemd service), or the Linux
x86_64, i386, arm64 and armv6 tarballs for the CLI. See
[CHANGELOG.md](CHANGELOG.md) for what changed in each release.

```bash
sudo dpkg -i epd_*_linux_armv6.deb
sudo editor /etc/default/epd && sudo systemctl restart epd
```

Server configuration (`/etc/default/epd`, or `epd serve` flags):

| Variable | Default | Purpose |
|----------|---------|---------|
| `EPD_DEVICE` | `epd7in5v2` | Panel model |
| `EPD_HTTP_PORT` | `8080` | REST + MCP port |
| `EPD_API_TOKEN` | unset | If set, every request needs `Authorization: Bearer <token>` |
| `EPD_STATE_DIR` | `/var/lib/epd` | Baselines, providers, secrets, schedule, history |
| `EPD_TIMEZONE` | `UTC` | Initial timezone (changeable via settings) |
| `EPD_RENDER_INTERVAL`, `EPD_MIN_INTERVAL` | `15m`, `30s` | Initial baseline re-render and minimum redraw intervals |
| `EPD_DEFAULT_TTL` | `15m` | Initial lifetime of a push sent without a `ttl` (`0` = until replaced) |

Refresh tuning (`EPD_REFRESH_*`) is commented in the file. The package
installs it mode 0600 and creates `/var/lib/epd`. API keys and tokens for
providers do not go here: set them as provider secrets
(`epd provider set NAME ... --secret api_key=...`).

Without a token the API is open to anyone who can reach the port; keep it on
a private network or set one.

## Use

```bash
export EPD_SERVER=http://DISPLAY_HOST:8080   # and EPD_API_TOKEN if set

printf '# Deploy finished\n\n- api: ok\n- web: ok\n' | epd push --ttl 30m
epd image photo.png                   # image file or https URL (--no-dither)
epd screen get -o now.png             # status + current frame
epd history && epd reshow <id>
epd baseline preview home.md -o preview.png
epd baseline save home home.md && epd baseline activate home
epd provider set weather --type weather --config '{"location":"60601","country":"US"}'
epd schedule set schedule.json
epd settings set timezone=America/Chicago
curl -s "$EPD_SERVER/api/v1/status"
```

Commands exit non-zero with the server's message on API errors (overflow
errors report the overflow in px). `epd --help` lists every command.

Add the MCP server to your agent with URL `http://DISPLAY_HOST:8080/mcp`
(plus the bearer header if you set a token).

## Examples

`examples/baselines/` has ready-to-install baselines, each with provider
config, a template, install steps (curl, CLI, MCP) and a golden render:

| Example | Shows |
|---------|-------|
| `tasks-weather-calendar` | Big date, weather card, Tududi tasks grouped by project (the v1 dashboard) |
| `notice` | One message in large text |
| `clock-weather` | Large clock, current weather, two-day forecast |

## Upgrading from v1

v2 removes gRPC, `--device host:port`, `refresh-dashboard` and its
`EPD_*`/`TUDUDI_*` dashboard variables. To get the v1 dashboard back:

1. Install v2 and set `EPD_TIMEZONE` (was `EPD_LOCATION`). `/etc/default/epd`
   is a conffile, so an upgrade keeps your v1 copy by default: install with
   `dpkg -i --force-confnew` (or merge `/etc/default/epd.dpkg-new` by hand)
   to get the v2 variables, and delete any leftover `.dpkg-old` copy, which
   still holds your v1 secrets.
2. Create the `tasks`, `projects` and `weather` providers from
   `examples/baselines/tasks-weather-calendar`, moving your Tududi token (and
   OpenWeatherMap key, if you keep that backend) into provider secrets.
3. Set `$project` in its template if you used `TUDUDI_PROJECT`; save and
   activate it.

## Development

```bash
devbox shell
make build && go test ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6 go build -o epd .   # Pi Zero
```

Contributor guide: [AGENTS.md](AGENTS.md).

## Supported displays

| Model | Tested on |
|-------|-----------|
| [epd7in5v2](https://www.waveshare.com/wiki/7.5inch_e-Paper_HAT) | Raspberry Pi Zero |
