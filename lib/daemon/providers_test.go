package daemon_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/justmiles/epd/lib/panel"
)

// upstream is an httptest JSON API that counts requests.
type upstream struct {
	*httptest.Server
	hits atomic.Int32
}

func newUpstream(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, hit int)) *upstream {
	t.Helper()
	u := &upstream{}
	u.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, r, int(u.hits.Add(1)))
	}))
	t.Cleanup(u.Close)
	return u
}

func setProvider(t *testing.T, h *daemontest.Harness, name string, body map[string]any) *daemontest.Response {
	t.Helper()
	return h.REST(t, http.MethodPut, "/api/v1/providers/"+name, body)
}

func mustSetProvider(t *testing.T, h *daemontest.Harness, name string, body map[string]any) {
	t.Helper()
	if resp := setProvider(t, h, name, body); resp.StatusCode != http.StatusOK {
		t.Fatalf("set provider %s: status %d, body %s", name, resp.StatusCode, resp.Body)
	}
}

func TestHTTPJSONProviderFeedsABaselineAndHonoursItsCacheTTL(t *testing.T) {
	up := newUpstream(t, func(w http.ResponseWriter, _ *http.Request, hit int) {
		fmt.Fprintf(w, `{"count": %d}`, hit)
	})
	h := daemontest.New(t, daemontest.WithRenderInterval(time.Minute), daemontest.WithMinInterval(time.Second))
	mustSetProvider(t, h, "counter", map[string]any{
		"type":   "http_json",
		"config": map[string]any{"url": up.URL, "cache_ttl": "10m"},
	})
	mustSaveBaseline(t, h, "count", "# Count {{ .counter.count }}")
	mustActivate(t, h, "count")

	if !sameFrame(h.Panel.Last(), literalFrame(t, "# Count 1")) {
		t.Fatal("baseline does not show the provider's data")
	}

	h.Clock.Advance(9 * time.Minute) // nine re-renders inside the TTL
	if n := up.hits.Load(); n != 1 {
		t.Fatalf("upstream hits before the TTL expired = %d, want 1", n)
	}

	h.Clock.Advance(time.Minute) // 10m: cache expired
	if n := up.hits.Load(); n != 2 {
		t.Fatalf("upstream hits after the TTL expired = %d, want 2", n)
	}
	if !sameFrame(h.Panel.Last(), literalFrame(t, "# Count 2")) {
		t.Fatal("baseline does not show the refetched data")
	}
}

type providerDataBody struct {
	Name      string         `json:"name"`
	Type      string         `json:"type"`
	FetchedAt *time.Time     `json:"fetched_at"`
	Stale     bool           `json:"stale"`
	Error     string         `json:"error"`
	Data      map[string]any `json:"data"`
	Truncated bool           `json:"truncated"`
}

func getProviderData(t *testing.T, h *daemontest.Harness, name string) providerDataBody {
	t.Helper()
	resp := h.REST(t, http.MethodGet, "/api/v1/providers/"+name+"/data", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get provider data %s: status %d, body %s", name, resp.StatusCode, resp.Body)
	}
	var out providerDataBody
	resp.JSON(t, &out)
	return out
}

func TestFailingUpstreamServesTheLastCachedDataFlaggedStale(t *testing.T) {
	up := newUpstream(t, func(w http.ResponseWriter, _ *http.Request, hit int) {
		if hit > 1 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, `{"count": 7}`)
	})
	h := daemontest.New(t, daemontest.WithRenderInterval(time.Minute), daemontest.WithMinInterval(time.Second))
	mustSetProvider(t, h, "counter", map[string]any{
		"type":   "http_json",
		"config": map[string]any{"url": up.URL, "cache_ttl": "1m"},
	})
	mustSaveBaseline(t, h, "dash", "# {{ if .providers.counter.stale }}Stale {{ end }}Count {{ .counter.count }}")
	mustActivate(t, h, "dash")

	h.Clock.Advance(time.Minute) // cache expired, refetch fails

	if up.hits.Load() < 2 {
		t.Fatal("the cache should have been refetched")
	}
	if !sameFrame(h.Panel.Last(), literalFrame(t, "# Stale Count 7")) {
		t.Fatal("template should see the cached data with the stale flag")
	}
	if st := getStatus(t, h); st.Baseline == nil || st.Baseline.Error != "" {
		t.Fatalf("a stale provider is not a render failure; baseline status = %+v", st.Baseline)
	}
	d := getProviderData(t, h, "counter")
	if !d.Stale || !strings.Contains(d.Error, "500") || d.Data["count"] != 7.0 {
		t.Fatalf("provider data = %+v, want cached count 7, stale, and the HTTP 500 error", d)
	}
}

func TestFailingUpstreamWithNoCacheGivesTheTemplateAnError(t *testing.T) {
	up := newUpstream(t, func(w http.ResponseWriter, _ *http.Request, _ int) {
		http.Error(w, "down", http.StatusBadGateway)
	})
	h := daemontest.New(t)
	mustSetProvider(t, h, "tasks", map[string]any{"type": "http_json", "config": map[string]any{"url": up.URL}})

	resp, out := preview(t, h, "# {{ with .providers.tasks.error }}Tasks unavailable{{ else }}{{ .tasks.items }}{{ end }}")

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, resp.Body)
	}
	got := panel.FromImage(decodePNG(t, out.ImagePNG), 800, 480)
	if !sameFrame(got, literalFrame(t, "# Tasks unavailable")) {
		t.Fatal("template should see the provider's error")
	}
	if w := strings.Join(out.Warnings, " "); !strings.Contains(w, `"tasks"`) || !strings.Contains(w, "502") {
		t.Fatalf("warnings = %q, want the tasks provider's error", out.Warnings)
	}
}

func TestHTTPJSONHeaderValuesCanReferenceSecrets(t *testing.T) {
	var gotAuth atomic.Value
	up := newUpstream(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		gotAuth.Store(r.Header.Get("Authorization"))
		fmt.Fprint(w, `{"ok": true}`)
	})
	h := daemontest.New(t)
	mustSetProvider(t, h, "tasks", map[string]any{
		"type":    "http_json",
		"config":  map[string]any{"url": up.URL, "headers": map[string]any{"Authorization": "Bearer ${secrets.token}"}},
		"secrets": map[string]any{"token": "tok-12345"},
	})

	if resp := h.REST(t, http.MethodGet, "/api/v1/providers/tasks/data", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("get data: status %d, body %s", resp.StatusCode, resp.Body)
	}

	if got, _ := gotAuth.Load().(string); got != "Bearer tok-12345" {
		t.Fatalf("upstream Authorization = %q, want the secret's value", got)
	}
}
