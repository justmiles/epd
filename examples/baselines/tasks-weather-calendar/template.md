{{- /*
  Tasks + weather + date: the v1 dashboard as a baseline.
  Providers: tasks and projects (http_json against the Tududi API), weather.

  $project: "" shows every project, grouped, top $perProject tasks each.
  A project name (case-insensitive substring) or numeric ID shows only that
  project as a flat list of up to $maxRows tasks, titled with its name.
  $maxRows: table rows (project headings + tasks) that fit under the title
  on the 480 px panel; 14 overflows.
*/ -}}
{{- $project := "" -}}
{{- $maxRows := 13 -}}
{{- $perProject := 3 -}}
{{- $maxGroups := 4 -}}

{{- define "pri" }}{{ $p := lower (toString (default "" .)) }}{{ if has $p (list "4" "urgent") }}^^{{ else if has $p (list "3" "high") }}^{{ else if has $p (list "1" "low") }}v{{ else }}={{ end }}{{ end -}}
{{- define "name" }}{{ abbrev .len (replace "|" "/" (toString .name)) }}{{ end -}}

{{- /* Tududi answers either a bare list or {"tasks": [...]}. */ -}}
{{- $tasks := .tasks -}}{{ if kindIs "map" $tasks }}{{ $tasks = $tasks.tasks }}{{ end -}}
{{- $projects := .projects -}}{{ if kindIs "map" $projects }}{{ $projects = $projects.projects }}{{ end -}}
{{- $names := dict -}}
{{- range $projects }}{{ $_ := set $names (toString (int .id)) .name }}{{ end -}}

{{- $header := "Tududi Tasks" -}}
{{- $only := "" -}}
{{- if $project }}{{ $header = $project }}{{ range $projects }}{{ if and (not $only) (or (eq (toString (int .id)) $project) (contains (lower $project) (lower .name))) }}{{ $only = toString (int .id) }}{{ $header = .name }}{{ end }}{{ end }}{{ end -}}

{{- /* Active only: drop completed (2) and archived (6). */ -}}
{{- $active := list -}}
{{- range $tasks }}{{ if not (has (lower (toString .status)) (list "2" "6" "done" "completed" "archived")) }}{{ if or (not $only) (eq (toString (int (default 0 .project_id))) $only) }}{{ $active = append $active . }}{{ end }}{{ end }}{{ end -}}
{{- /* Priority first (urgent on top), then due date; unset values last. */ -}}
{{- $active = $active | sortBy "due_date" | sortBy "-priority" -}}

:::columns 256fr 543fr gap=1
:::col invert
![](widget:date?size=256x230)

![](widget:weather?provider=weather&location=false&size=256x234)
:::col
![]({{ printf "widget:text?size=543x56&bold=false&invert=true&text=%s" (urlquery $header) }})

{{ if not $active -}}
_No active tasks._
{{- else if $project -}}
| Task | Pri |
|------|-----|
{{ range $i, $t := $active }}{{ if lt $i $maxRows }}| {{ template "name" (dict "name" $t.name "len" 58) }} | {{ template "pri" $t.priority }} |
{{ end }}{{ end }}
{{- else -}}
{{- $groups := groupBy "project_id" $active -}}
{{- /* Projects ordered by their top task; tasks without a project last. */ -}}
{{- $ordered := list -}}
{{- $rows := 0 -}}
{{- range $groups }}{{ if .key }}{{ $ordered = append $ordered . }}{{ end }}{{ end -}}
{{- range $groups }}{{ if not .key }}{{ $ordered = append $ordered . }}{{ end }}{{ end -}}
| Task | Pri |
|------|-----|
{{ range $gi, $g := $ordered }}{{ if and (lt $gi $maxGroups) (lt $rows (sub $maxRows 1)) -}}
{{ $rows = add $rows 1 }}| **{{ if $g.key }}{{ get $names (toString (int $g.key)) | default (printf "Project %d" (int $g.key)) }}{{ else }}Other{{ end }}** | |
{{ range $i, $t := $g.items }}{{ if and (lt $i $perProject) (lt $rows $maxRows) }}{{ $rows = add $rows 1 }}| {{ template "name" (dict "name" $t.name "len" 46) }} | {{ template "pri" $t.priority }} |
{{ end }}{{ end }}{{ end }}{{ end -}}
{{- end }}
:::
