# notice

One short message drawn as large as fits (`widget:text`), with a small
footer line and the render time. No providers. Edit `$message` and
`$footer` at the top of `template.md`; keep the message to a few words.

![golden](../testdata/golden/notice.png)

## Install (REST)

```bash
EPD=http://DISPLAY_HOST:8080/api/v1      # add -H "Authorization: Bearer $EPD_API_TOKEN" if the server has a token
jq -n --rawfile t template.md '{template: $t}' |
  curl -fsS -X PUT "$EPD/baselines/notice" -H 'Content-Type: application/json' -d @-
curl -fsS -X POST "$EPD/baselines/notice/activate"
```

CLI: `epd baseline save notice template.md && epd baseline activate notice`.

For a one-off notice that should not become a baseline, push it instead
(`show_markdown` / `epd push template.md --ttl 2h`).

## Install (MCP)

`save_baseline` (name `notice`, template = `template.md`), then
`activate_baseline`.
