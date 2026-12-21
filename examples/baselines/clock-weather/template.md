{{- /* Minimal clock and weather. Needs a weather provider named "weather". */ -}}
![](widget:clock?size=800x260&format=12h)

:::columns 1fr 1fr
:::col
![](widget:weather?provider=weather&size=390x170)
:::col
{{ range $i, $d := .weather.daily }}{{ if and (gt $i 0) (lt $i 3) -}}
![](icon:{{ $d.icon }}){width=32} **{{ toDate "2006-01-02" $d.date | date "Monday" }}** {{ round $d.high 0 }}° / {{ round $d.low 0 }}° {{ $d.conditions }}

{{ end }}{{ end -}}
:::
