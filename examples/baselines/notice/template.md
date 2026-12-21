{{- /* Edit these two lines. Keep the message short: it is drawn as large as fits. */ -}}
{{- $message := "In a meeting until 2pm" -}}
{{- $footer := "Notice" -}}
![]({{ printf "widget:text?size=800x400&text=%s" (urlquery $message) }})

![]({{ printf "widget:text?size=800x60&bold=false&text=%s" (urlquery (printf "%s - %s" $footer (now | date "Mon Jan 2, 3:04 PM"))) }})
