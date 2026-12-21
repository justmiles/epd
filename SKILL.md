`epd` is a Go CLI that drives Waveshare e-paper displays. `epd serve` runs on the Raspberry Pi wired to the display; the other commands push content to it over its REST API.

> **Note:** The e-paper display is 800×480 pixels — there is very limited screen real estate. Keep body text short and concise. Avoid walls of text; prefer brief summaries, small tables, or short bullet lists.

## Prerequisites

- A reachable server (`epd serve`) on the Raspberry Pi wired to a supported Waveshare e-paper display.
- The `epd` binary on the machine issuing commands (or any HTTP client: the REST API is under `/api/v1`).

## Installation

### Pre-compiled binaries

Download from GitHub Releases: <https://github.com/justmiles/epd/releases>

- `epd_Linux_x86_64.tar.gz` — for standard Linux (amd64)
- `epd_Linux_armv6.tar.gz` — for Raspberry Pi (ARMv6)
- `epd_<version>_linux_armv6.deb` — Debian package for Raspberry Pi (installs systemd service)

### Debian package (Raspberry Pi)

```bash
sudo dpkg -i epd_*.deb
# Configures systemd service at /etc/systemd/system/epd.service
# Environment file at /etc/default/epd (EPD_HTTP_PORT, EPD_API_TOKEN, EPD_STATE_DIR, EPD_TIMEZONE)
# State directory at /var/lib/epd
```

## Architecture

`epd serve` on the Pi owns the panel and serves REST (`/api/v1`) and MCP (`/mcp`) on one HTTP port (default `8080`). All other commands are REST clients; none touch GPIO.

## Global Flags

| Flag | Env Var | Default | Description |
|------|---------|---------|-------------|
| `--server` | `EPD_SERVER` | `http://localhost:8080` | Base URL of `epd serve` |
| `--token` | `EPD_API_TOKEN` | — | Bearer token, if the server requires one |

## Commands

| Command | Description |
|---------|-------------|
| `epd push [file.md\|-]` | Show a Markdown template (`--ttl 10m`, `--refresh auto\|partial\|full`, `--title`) |
| `epd image <file\|url>` | Show an image (`--ttl`, `--refresh`, `--no-dither`) |
| `epd clear` | Blank the panel |
| `epd screen get [-o frame.png]` | Print status; `-o` saves the current frame |
| `epd history`, `epd reshow <id> [--ttl]` | List / re-show recent screens |
| `epd baseline save <name> [file\|-]`, `activate`, `list`, `delete`, `preview [file] [-o png]` | Default screens |
| `epd provider set <name> --type T [--config JSON\|@file] [--secret K=V]`, `list`, `delete`, `data` | Live data for templates |
| `epd schedule set [file.json\|-]`, `get` | Baseline schedule |
| `epd settings get`, `set key=value...` | Server settings |
| `epd serve` | Run the server (`--device`, `--http-port`, `--api-token`, `--state-dir`, `--timezone`; env `EPD_*`) |

API errors exit non-zero with the server's message; overflow errors report the overflow in px.

## Typical Agent Workflows

```bash
export EPD_SERVER=http://<host>:8080 EPD_API_TOKEN=...

# Push a short status for 30 minutes
cat > /tmp/status.md << 'EOF'
| Service | Status |
|---------|--------|
| API     | Up     |
| Cache   | Degraded |
EOF
epd push /tmp/status.md --title "System Status" --ttl 30m

# Check a template fits before saving it as a baseline
epd baseline preview home.md -o /tmp/preview.png
epd baseline save home home.md && epd baseline activate home

# See what is on the panel
epd screen get -o /tmp/frame.png
```

## Supported Displays

| Model | Tested Hardware |
|-------|-----------------|
| `epd7in5v2` | Raspberry Pi Zero |
