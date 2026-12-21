package tmpl_test

import (
	"strings"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/tmpl"
)

var fixedNow = time.Date(2026, time.January, 2, 15, 4, 5, 0, time.UTC)

func run(t *testing.T, src string, data any) string {
	t.Helper()
	out, err := tmpl.Execute(src, data, tmpl.Options{Now: func() time.Time { return fixedNow }})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	return out
}

// tasks is fixture data shaped like decoded JSON from a provider.
func tasks() []any {
	return []any{
		map[string]any{"name": "Write report", "status": "open", "priority": float64(2), "project": "Work"},
		map[string]any{"name": "Buy milk", "status": "done", "priority": float64(3), "project": "Home"},
		map[string]any{"name": "Fix bug", "status": "open", "priority": float64(1), "project": "Work"},
		map[string]any{"name": "Call mom", "status": "open", "priority": float64(3), "project": "Home"},
	}
}

func TestTzConvertsATimeToTheNamedZone(t *testing.T) {
	got := run(t, `{{ now | tz "America/Chicago" | date "15:04 MST" }}`, nil)
	if got != "09:04 CST" {
		t.Fatalf("got %q, want 09:04 CST", got)
	}
}

func TestWhereFiltersByFieldValue(t *testing.T) {
	got := run(t, `{{ range where "status" "open" .tasks }}{{ .name }};{{ end }}`, map[string]any{"tasks": tasks()})
	if got != "Write report;Fix bug;Call mom;" {
		t.Fatalf("got %q", got)
	}
}

func TestWhereComparesNumbersAcrossTypes(t *testing.T) {
	// JSON numbers decode as float64; template literals are int.
	got := run(t, `{{ range where "priority" 3 .tasks }}{{ .name }};{{ end }}`, map[string]any{"tasks": tasks()})
	if got != "Buy milk;Call mom;" {
		t.Fatalf("got %q", got)
	}
}

func TestWhereFollowsDottedPaths(t *testing.T) {
	data := map[string]any{"items": []any{
		map[string]any{"n": "a", "meta": map[string]any{"tag": "x"}},
		map[string]any{"n": "b", "meta": map[string]any{"tag": "y"}},
	}}
	if got := run(t, `{{ range where "meta.tag" "y" .items }}{{ .n }}{{ end }}`, data); got != "b" {
		t.Fatalf("got %q", got)
	}
}

func TestSortByOrdersAscendingAndDescendingWithDash(t *testing.T) {
	data := map[string]any{"tasks": tasks()}
	if got := run(t, `{{ range sortBy "priority" .tasks }}{{ .name }};{{ end }}`, data); got != "Fix bug;Write report;Buy milk;Call mom;" {
		t.Fatalf("asc: got %q", got)
	}
	if got := run(t, `{{ range sortBy "-name" .tasks }}{{ .name }};{{ end }}`, data); got != "Write report;Fix bug;Call mom;Buy milk;" {
		t.Fatalf("desc: got %q", got)
	}
}

func TestSortByDoesNotReorderTheInput(t *testing.T) {
	data := map[string]any{"tasks": tasks()}
	got := run(t, `{{ $s := sortBy "priority" .tasks }}{{ (index .tasks 0).name }}`, data)
	if got != "Write report" {
		t.Fatalf("input was reordered: first = %q", got)
	}
}

func TestGroupByGroupsInOrderOfFirstAppearance(t *testing.T) {
	src := `{{ range groupBy "project" .tasks }}[{{ .key }}:{{ range .items }}{{ .name }},{{ end }}]{{ end }}`
	got := run(t, src, map[string]any{"tasks": tasks()})
	if got != "[Work:Write report,Fix bug,][Home:Buy milk,Call mom,]" {
		t.Fatalf("got %q", got)
	}
}

func TestFunctionsComposeInPipelines(t *testing.T) {
	src := `{{ range .tasks | where "status" "open" | sortBy "priority" | groupBy "project" }}{{ .key }}={{ len .items }} {{ end }}`
	if got := run(t, src, map[string]any{"tasks": tasks()}); got != "Work=2 Home=1 " {
		t.Fatalf("got %q", got)
	}
}

func TestCommonSprigFunctionsWork(t *testing.T) {
	src := `{{ "hello" | upper }} {{ list 1 2 3 | len }} {{ .missing | default "n/a" }} {{ "a,b" | splitList "," | join "+" }} {{ trunc 3 "abcdef" }}`
	if got := run(t, src, map[string]any{}); got != "HELLO 3 n/a a+b abc" {
		t.Fatalf("got %q", got)
	}
}

func TestDateFormatsInTheTimesOwnZone(t *testing.T) {
	// sprig's date would convert to the process zone; templates must not depend on it.
	if got := run(t, `{{ now | tz "Asia/Tokyo" | date "2006-01-02 15:04" }}`, nil); got != "2026-01-03 00:04" {
		t.Fatalf("got %q", got)
	}
}

func TestEnvironmentAndNetworkFunctionsAreUnavailable(t *testing.T) {
	for _, fn := range []string{"env", "expandenv", "getHostByName", "genPrivateKey", "bcrypt", "htpasswd", "derivePassword", "genCA"} {
		_, err := tmpl.Execute(`{{ `+fn+` "x" }}`, nil, tmpl.Options{})
		if err == nil || !strings.Contains(err.Error(), "not defined") {
			t.Errorf("%s: err = %v, want not defined", fn, err)
		}
	}
}

func TestErrorsCarryTheLineNumber(t *testing.T) {
	_, err := tmpl.Execute("# Title\n\n{{ .x | nosuchfunc }}\n", nil, tmpl.Options{})
	if err == nil || !strings.Contains(err.Error(), ":3:") {
		t.Fatalf("parse err = %v, want line 3", err)
	}
	_, err = tmpl.Execute("a\nb\n{{ fail \"boom\" }}", nil, tmpl.Options{})
	if err == nil || !strings.Contains(err.Error(), ":3:") || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("exec err = %v, want line 3 and message", err)
	}
}

func TestHugeRangesAndOutputAreRejected(t *testing.T) {
	if _, err := tmpl.Execute(`{{ range until 100000000 }}x{{ end }}`, nil, tmpl.Options{}); err == nil {
		t.Fatal("until 1e8 should be rejected")
	}
	if _, err := tmpl.Execute(`{{ range until 9000 }}{{ repeat 100 "x" }}{{ end }}`, nil, tmpl.Options{}); err == nil {
		t.Fatal("900KB of output should be rejected")
	}
}
