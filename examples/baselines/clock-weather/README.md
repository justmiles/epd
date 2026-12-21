# clock-weather

A large clock with the date, the current weather card and the next two
days of forecast. The clock shows the time of the last render, so lower
`render_interval` (e.g. `set_settings {"render_interval": "1m"}`) if it
should track the minute; unchanged frames are not redrawn.

![golden](../testdata/golden/clock-weather.png)

## Providers

| File | Instance | Type | Needs |
|------|----------|------|-------|
| `providers/weather.json` | `weather` | `weather` | a location; no key (Open-Meteo) |

Edit `location`, `country` and `units` (`imperial` or `metric`). For
OpenWeatherMap add `"backend": "openweathermap"` and the secret `api_key`.

## Install (REST)

```bash
EPD=http://DISPLAY_HOST:8080/api/v1      # add -H "Authorization: Bearer $EPD_API_TOKEN" if the server has a token
curl -fsS -X PUT "$EPD/providers/weather" -H 'Content-Type: application/json' -d @providers/weather.json
jq -n --rawfile t template.md '{template: $t}' |
  curl -fsS -X PUT "$EPD/baselines/clock-weather" -H 'Content-Type: application/json' -d @-
curl -fsS -X POST "$EPD/baselines/clock-weather/activate"
```

CLI: `epd provider set weather --type weather --config @<(jq .config providers/weather.json)`,
then `epd baseline save clock-weather template.md && epd baseline activate clock-weather`.

## Install (MCP)

`set_provider` (name `weather`, `type` and `config` from the file),
`save_baseline` (name `clock-weather`, template = `template.md`), then
`activate_baseline`.
