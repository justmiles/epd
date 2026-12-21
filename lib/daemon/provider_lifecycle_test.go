package daemon_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/justmiles/epd/lib/panel"
)

func TestChangingProviderConfigReRendersTheActiveBaseline(t *testing.T) {
	one := newUpstream(t, func(w http.ResponseWriter, _ *http.Request, _ int) { fmt.Fprint(w, `{"word": "one"}`) })
	two := newUpstream(t, func(w http.ResponseWriter, _ *http.Request, _ int) { fmt.Fprint(w, `{"word": "two"}`) })
	h := daemontest.New(t, daemontest.WithMinInterval(time.Second))
	mustSetProvider(t, h, "src", map[string]any{"type": "http_json", "config": map[string]any{"url": one.URL}})
	mustSaveBaseline(t, h, "word", "# Word {{ .src.word }}")
	mustActivate(t, h, "word")

	mustSetProvider(t, h, "src", map[string]any{"type": "http_json", "config": map[string]any{"url": two.URL}})
	h.Clock.Advance(time.Second) // let the panel queue's minimum interval pass

	if !sameFrame(h.Panel.Last(), literalFrame(t, "# Word two")) {
		t.Fatal("the active baseline should re-render with the new provider config")
	}

	if resp := h.REST(t, http.MethodDelete, "/api/v1/providers/src", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("delete: status %d, body %s", resp.StatusCode, resp.Body)
	}
	h.Clock.Advance(time.Second)
	if !sameFrame(h.Panel.Last(), literalFrame(t, "# Word <no value>")) {
		t.Fatal("deleting the provider should re-render the active baseline without it")
	}
	if resp := h.REST(t, http.MethodDelete, "/api/v1/providers/src", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("deleting again: status %d, want 404", resp.StatusCode)
	}
}

func TestGetProviderDataReturnsTheCachedJSON(t *testing.T) {
	up := newUpstream(t, func(w http.ResponseWriter, _ *http.Request, _ int) {
		fmt.Fprint(w, `{"items": [{"name": "Write tests", "priority": 2}], "total": 1}`)
	})
	h := daemontest.New(t)
	mustSetProvider(t, h, "tasks", map[string]any{"type": "http_json", "config": map[string]any{"url": up.URL, "cache_ttl": "1h"}})

	d := getProviderData(t, h, "tasks")
	again := getProviderData(t, h, "tasks")

	if d.Type != "http_json" || d.Stale || d.Error != "" || d.FetchedAt == nil || !d.FetchedAt.Equal(daemontest.Epoch) {
		t.Fatalf("provider data = %+v", d)
	}
	items, _ := d.Data["items"].([]any)
	if d.Data["total"] != 1.0 || len(items) != 1 || items[0].(map[string]any)["name"] != "Write tests" {
		t.Fatalf("data = %v, want the upstream JSON as-is", d.Data)
	}
	if up.hits.Load() != 1 || again.Data["total"] != 1.0 {
		t.Fatalf("second read should come from the cache (hits = %d)", up.hits.Load())
	}
	if resp := h.REST(t, http.MethodGet, "/api/v1/providers/nope/data", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown provider: status %d, want 404", resp.StatusCode)
	}
}

func TestGetProviderDataTruncatesLargeData(t *testing.T) {
	up := newUpstream(t, func(w http.ResponseWriter, _ *http.Request, _ int) {
		fmt.Fprint(w, `{"items": [`)
		for i := range 2000 {
			if i > 0 {
				fmt.Fprint(w, ",")
			}
			fmt.Fprintf(w, `{"id": %d, "text": %q}`, i, strings.Repeat("x", 100))
		}
		fmt.Fprint(w, `]}`)
	})
	h := daemontest.New(t)
	mustSetProvider(t, h, "big", map[string]any{"type": "http_json", "config": map[string]any{"url": up.URL}})

	resp := h.REST(t, http.MethodGet, "/api/v1/providers/big/data", nil)
	var d providerDataBody
	resp.JSON(t, &d)

	if !d.Truncated || len(resp.Body) > 64<<10 {
		t.Fatalf("truncated = %v, body %d bytes; want a truncated response", d.Truncated, len(resp.Body))
	}
	// Templates still get everything.
	_, out := preview(t, h, "# {{ len .big.items }}")
	if got := panel.FromImage(decodePNG(t, out.ImagePNG), 800, 480); !sameFrame(got, literalFrame(t, "# 2000")) {
		t.Fatal("templates should see the full data")
	}
}

func TestSetProviderRejectsBadInput(t *testing.T) {
	h := daemontest.New(t)
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"Bad-Name", map[string]any{"type": "http_json", "config": map[string]any{"url": "http://x"}}},
		{"time", map[string]any{"type": "http_json", "config": map[string]any{"url": "http://x"}}},
		{"providers", map[string]any{"type": "http_json", "config": map[string]any{"url": "http://x"}}},
		{"ok", map[string]any{"type": "nosuchtype"}},
		{"ok", map[string]any{"type": "http_json", "config": map[string]any{}}},
		{"ok", map[string]any{"type": "http_json", "config": map[string]any{"url": "ftp://x"}}},
		{"ok", map[string]any{"type": "http_json", "config": map[string]any{"url": "http://x", "typo": 1}}},
		{"ok", map[string]any{"type": "http_json", "config": map[string]any{"url": "http://x", "cache_ttl": "soon"}}},
	} {
		if resp := setProvider(t, h, tc.name, tc.body); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("set %s %v: status %d, want 400 (body %s)", tc.name, tc.body, resp.StatusCode, resp.Body)
		}
	}
	var list struct {
		Providers []any `json:"providers"`
	}
	h.REST(t, http.MethodGet, "/api/v1/providers", nil).JSON(t, &list)
	if len(list.Providers) != 0 {
		t.Fatalf("rejected providers were stored: %v", list.Providers)
	}
}
