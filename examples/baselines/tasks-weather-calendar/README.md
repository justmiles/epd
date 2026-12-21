# tasks-weather-calendar

The v1 dashboard as a baseline: a large date block and weather card on the
left (white on black), Tududi tasks on the right. Active tasks only (not
completed or archived), sorted by priority then due date, names truncated,
priority as `^^` urgent, `^` high, `=` medium/unset, `v` low.

- All projects (default): grouped by project, top 3 tasks each, at most 4
  groups, tasks without a project last under "Other", 13 table rows at most
  (`$maxRows`; 14 overflows the panel). Title "Tududi Tasks".
- One project: set `$project` at the top of `template.md` to a project name
  (case-insensitive substring) or numeric ID. Flat list of up to 13 tasks,
  titled with the project name.

![golden](../testdata/golden/tasks-weather-calendar.png)

## Providers

| File | Instance | Type | Needs |
|------|----------|------|-------|
| `providers/tasks.json` | `tasks` | `http_json` | Tududi URL, API token (secret `token`) |
| `providers/projects.json` | `projects` | `http_json` | same URL and token |
| `providers/weather.json` | `weather` | `weather` | a location; no key (Open-Meteo) |

Replace `https://tududi.example.com` with your Tududi base URL and
`YOUR_TUDUDI_API_TOKEN` with a token from Tududi Settings > API Tokens. Edit
the weather `location`/`country`/`units`.

## Install (REST)

```bash
EPD=http://DISPLAY_HOST:8080/api/v1      # add -H "Authorization: Bearer $EPD_API_TOKEN" if the server has a token
TUDUDI_URL=https://tududi.example.com
TUDUDI_TOKEN=...

for p in tasks projects weather; do
  sed -e "s#https://tududi.example.com#$TUDUDI_URL#" -e "s#YOUR_TUDUDI_API_TOKEN#$TUDUDI_TOKEN#" providers/$p.json |
    curl -fsS -X PUT "$EPD/providers/$p" -H 'Content-Type: application/json' -d @-
done
curl -fsS "$EPD/providers/tasks/data"     # check the fetch worked (error/stale)

jq -n --rawfile t template.md '{template: $t}' |
  curl -fsS -X PUT "$EPD/baselines/tasks-weather-calendar" -H 'Content-Type: application/json' -d @-
curl -fsS -X POST "$EPD/baselines/tasks-weather-calendar/activate"
```

CLI equivalent: `epd provider set tasks --type http_json --config '{"url":".../api/v1/tasks","headers":{"Authorization":"Bearer ${secrets.token}"}}' --secret token=...`,
then `epd baseline save tasks-weather-calendar template.md` and
`epd baseline activate tasks-weather-calendar`.

## Install (MCP)

Ask your agent to: call `set_provider` with each file's `type`, `config` and
`secrets` (name = file name), check with `get_provider_data`, then
`render_preview` the template, `save_baseline` it as
`tasks-weather-calendar`, and `activate_baseline`.
