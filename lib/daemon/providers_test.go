package daemon_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon/daemontest"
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
