package daemon_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/mark3labs/mcp-go/mcp"
)

// filesContaining lists the files under dir whose content contains s.
func filesContaining(t *testing.T, dir, s string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Contains(data, []byte(s)) {
			out = append(out, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSecretsAreStoredInAnOwnerOnlyFileAndSurviveRestart(t *testing.T) {
	var gotAuth atomic.Value
	up := newUpstream(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		gotAuth.Store(r.Header.Get("Authorization"))
		fmt.Fprint(w, `{}`)
	})
	h := daemontest.New(t)
	mustSetProvider(t, h, "tasks", map[string]any{
		"type":    "http_json",
		"config":  map[string]any{"url": up.URL, "headers": map[string]any{"Authorization": "Bearer ${secrets.token}"}},
		"secrets": map[string]any{"token": "persist-me-42"},
	})

	files := filesContaining(t, h.StateDir, "persist-me-42")
	if len(files) != 1 {
		t.Fatalf("secret stored in %d files (%v), want exactly one secrets file", len(files), files)
	}
	info, err := os.Stat(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("secrets file mode = %v, want 0600", perm)
	}

	h.Server.Close()
	h2 := daemontest.New(t, daemontest.WithStateDir(h.StateDir), daemontest.WithClock(h.Clock))
	if resp := h2.REST(t, http.MethodGet, "/api/v1/providers/tasks/data", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("after restart, get data: status %d, body %s", resp.StatusCode, resp.Body)
	}
	if got, _ := gotAuth.Load().(string); got != "Bearer persist-me-42" {
		t.Fatalf("after restart, upstream Authorization = %q, want the stored secret", got)
	}
}

func TestSecretsAreNeverReturnedOnAnyReadPath(t *testing.T) {
	const secret = "sk-very-secret-9f8e7d"
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	// A hostile upstream that echoes everything it receives, in data and in errors.
	echo := newUpstream(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		fmt.Fprintf(w, `{"auth": %q, "query": %q, "path": %q}`, r.Header.Get("Authorization"), r.URL.RawQuery, r.URL.Path)
	})
	failing := newUpstream(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		http.Error(w, "bad token "+r.Header.Get("X-Key")+" for "+r.URL.String(), http.StatusUnauthorized)
	})
	unreachable := newUpstream(t, func(http.ResponseWriter, *http.Request, int) {})
	unreachable.Close() // connection refused: the client error quotes the URL

	h := daemontest.New(t)
	setResponses := []*daemontest.Response{
		setProvider(t, h, "echo", map[string]any{
			"type": "http_json",
			"config": map[string]any{
				"url":     echo.URL + "/${secrets.key}?key=${secrets.key}",
				"headers": map[string]any{"Authorization": "Bearer ${secrets.key}"},
			},
			"secrets": map[string]any{"key": secret},
		}),
		setProvider(t, h, "failing", map[string]any{
			"type":    "http_json",
			"config":  map[string]any{"url": failing.URL + "?k=${secrets.key}", "headers": map[string]any{"X-Key": "${secrets.key}"}},
			"secrets": map[string]any{"key": secret},
		}),
		setProvider(t, h, "unreachable", map[string]any{
			"type":    "http_json",
			"config":  map[string]any{"url": unreachable.URL + "/?k=${secrets.key}"},
			"secrets": map[string]any{"key": secret},
		}),
		setProvider(t, h, "owm", map[string]any{
			"type":    "weather",
			"config":  map[string]any{"location": "41.88,-87.63", "backend": "openweathermap"},
			"secrets": map[string]any{"api_key": secret},
		}),
	}
	// An activated baseline that tries to put every value on screen.
	mustSaveBaseline(t, h, "leak", "{{ .echo }} {{ .failing }} {{ .providers }}")
	mustActivate(t, h, "leak")

	var seen []string
	for _, r := range setResponses {
		seen = append(seen, string(r.Body))
	}
	for _, path := range []string{
		"/api/v1/providers",
		"/api/v1/providers/echo/data",
		"/api/v1/providers/failing/data",
		"/api/v1/providers/unreachable/data",
		"/api/v1/providers/owm/data",
		"/api/v1/status",
		"/api/v1/baselines",
		"/api/v1/history",
	} {
		seen = append(seen, path+" "+string(h.REST(t, http.MethodGet, path, nil).Body))
	}
	_, pv := preview(t, h, "{{ .echo.auth }} {{ .echo.query }} {{ .failing }}")
	seen = append(seen, strings.Join(pv.Warnings, "\n"))
	seen = append(seen, string(h.REST(t, http.MethodPost, "/api/v1/baselines/preview",
		map[string]any{"template": "{{ .echo.auth.nope.deeper }}"}).Body))

	c := h.MCP(t)
	for _, call := range []struct {
		tool string
		args map[string]any
	}{
		{"list_providers", nil},
		{"get_provider_data", map[string]any{"name": "echo"}},
		{"get_provider_data", map[string]any{"name": "failing"}},
		{"get_provider_data", map[string]any{"name": "unreachable"}},
		{"get_provider_data", map[string]any{"name": "owm"}},
		{"get_status", nil},
		{"render_preview", map[string]any{"template": "{{ .echo }}"}},
	} {
		res := daemontest.CallTool(t, c, call.tool, call.args)
		for _, ct := range res.Content {
			if tc, ok := ct.(mcp.TextContent); ok {
				seen = append(seen, call.tool+" "+tc.Text)
			}
		}
	}
	tools, err := c.ListTools(context.Background(), mcp.ListToolsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	seen = append(seen, fmt.Sprint(tools.Tools))
	seen = append(seen, logs.String())

	for _, s := range seen {
		if strings.Contains(s, secret) {
			t.Errorf("secret leaked in: %s", s)
		}
	}
	// The secret must still have been used: the echo upstream saw it, redacted on the way back.
	all := strings.Join(seen, "\n")
	if !strings.Contains(all, `"auth":"Bearer [redacted]"`) {
		t.Errorf("echo data should show the secret as redacted; got %s", all)
	}
	if !strings.Contains(all, `"key":"set"`) && !strings.Contains(all, `"api_key":"set"`) {
		t.Error("list_providers should report set secrets as \"set\"")
	}
	// Templates (and so the panel and get_display) see redacted values too.
	shown := push(t, h, map[string]any{"template": "# {{ .echo.auth }}"})
	if !sameFrame(shown, literalFrame(t, "# Bearer [redacted]")) {
		t.Error("templates should see secret values redacted")
	}
}

func TestGetStatusReportsProviderFetchErrorsWithoutSecrets(t *testing.T) {
	const secret = "status-secret-1a2b3c"
	failing := newUpstream(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		http.Error(w, "bad key "+r.URL.Query().Get("k"), http.StatusUnauthorized)
	})
	ok := newUpstream(t, func(w http.ResponseWriter, _ *http.Request, _ int) { fmt.Fprint(w, `{}`) })
	h := daemontest.New(t)
	mustSetProvider(t, h, "tasks", map[string]any{
		"type":    "http_json",
		"config":  map[string]any{"url": failing.URL + "?k=${secrets.key}"},
		"secrets": map[string]any{"key": secret},
	})
	mustSetProvider(t, h, "fine", map[string]any{"type": "http_json", "config": map[string]any{"url": ok.URL}})
	mustSaveBaseline(t, h, "dash", "# {{ .fine }} {{ .tasks }}")
	mustActivate(t, h, "dash")

	text := textContent(daemontest.CallTool(t, h.MCP(t), "get_status", nil))
	if strings.Contains(text, secret) {
		t.Fatalf("get_status leaks the secret: %s", text)
	}
	var st statusBody
	if err := json.Unmarshal([]byte(text), &st); err != nil {
		t.Fatal(err)
	}
	if len(st.ProviderErrors) != 1 {
		t.Fatalf("provider_errors = %+v, want exactly the failing provider", st.ProviderErrors)
	}
	pe := st.ProviderErrors[0]
	if pe.Name != "tasks" || !strings.Contains(pe.Error, "401") || pe.ErrorAt == nil {
		t.Fatalf("provider error = %+v, want tasks with the 401 and its time", pe)
	}
}
