# Electronic Paper Device

Drive a supported Electronic Paper Display. `epd serve` runs on the device connected to the display (e.g. your Raspberry Pi) and is the only process that touches the panel. It serves a REST API (`/api/v1`) and an MCP endpoint (`/mcp`) on one HTTP port. Every other command is a REST client.

## Usage

```bash
# On the Pi (the .deb runs this as a systemd service, configured in /etc/default/epd)
epd serve --http-port 8080 --api-token "$EPD_API_TOKEN"

# From any machine
export EPD_SERVER=http://pi.local:8080 EPD_API_TOKEN=...
epd push notice.md --ttl 10m          # Markdown template (file or stdin)
epd image photo.png                   # image file or https URL
epd clear
epd screen get -o frame.png           # status + current frame
epd history && epd reshow <id>
epd baseline preview home.md -o preview.png
epd baseline save home home.md && epd baseline activate home
epd provider set weather --type weather --config '{"location":"60601","country":"US"}'
epd schedule set schedule.json
epd settings set timezone=America/Chicago
```

Commands exit non-zero with the server's message on API errors (overflow errors report the overflow in px).



![dashboard-image](https://github.com/justmiles/epd/releases/download/1.0.0/dashboard-image.png)


## Supported Displays

| Model                                                           | Tested On         |
| --------------------------------------------------------------- | ----------------- |
| [epd7in5v2](https://www.waveshare.com/wiki/7.5inch_e-Paper_HAT) | Raspberry PI Zero |
