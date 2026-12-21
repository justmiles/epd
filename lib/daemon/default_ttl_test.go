package daemon_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon/daemontest"
)

func TestPushWithoutTTLGetsTheDefaultTTL(t *testing.T) {
	h := daemontest.New(t, daemontest.WithDefaultTTL(15*time.Minute))
	push(t, h, map[string]any{"template": "# Notes from the call"})

	want := daemontest.Epoch.Add(15 * time.Minute)
	if st := getStatus(t, h); st.Kind != "push" || st.ExpiresAt == nil || !st.ExpiresAt.Equal(want) {
		t.Fatalf("status = %+v, want push expiring at %v", st, want)
	}
	h.Clock.Advance(15 * time.Minute)
	if st := getStatus(t, h); st.Kind != "none" {
		t.Fatalf("status after the default TTL = %+v, want the baseline slot", st)
	}
}

func TestExplicitTTLOverridesTheDefault(t *testing.T) {
	h := daemontest.New(t, daemontest.WithDefaultTTL(15*time.Minute))
	push(t, h, map[string]any{"template": "# Deploy", "ttl": "2h"})

	if st := getStatus(t, h); st.ExpiresAt == nil || !st.ExpiresAt.Equal(daemontest.Epoch.Add(2*time.Hour)) {
		t.Fatalf("expires_at = %v, want epoch+2h", st.ExpiresAt)
	}
}

func TestTTLNoneOrZeroPinsThePushDespiteTheDefault(t *testing.T) {
	for _, ttl := range []any{"none", "None", 0, "0"} {
		h := daemontest.New(t, daemontest.WithDefaultTTL(15*time.Minute))
		push(t, h, map[string]any{"template": "# Pinned", "ttl": ttl})

		h.Clock.Advance(24 * time.Hour)
		if st := getStatus(t, h); st.Kind != "push" || st.ExpiresAt != nil {
			t.Fatalf("ttl %v: status = %+v, want a push with no expiry", ttl, st)
		}
	}
}

func TestShowImageAndReshowUseTheDefaultTTL(t *testing.T) {
	h := daemontest.New(t, daemontest.WithDefaultTTL(10*time.Minute))
	resp := h.REST(t, http.MethodPost, "/api/v1/screens/image", map[string]any{"png": rampPNG(t, 64, 64)})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("show image: status %d, body %s", resp.StatusCode, resp.Body)
	}
	if st := getStatus(t, h); st.ExpiresAt == nil || !st.ExpiresAt.Equal(daemontest.Epoch.Add(10*time.Minute)) {
		t.Fatalf("show_image expires_at = %v, want epoch+10m", st.ExpiresAt)
	}

	st := getStatus(t, h)
	h.Clock.Advance(time.Hour)
	resp = h.REST(t, http.MethodPost, "/api/v1/history/"+st.HistoryID+"/reshow", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reshow: status %d, body %s", resp.StatusCode, resp.Body)
	}
	if st := getStatus(t, h); st.ExpiresAt == nil || !st.ExpiresAt.Equal(daemontest.Epoch.Add(time.Hour+10*time.Minute)) {
		t.Fatalf("reshow expires_at = %v, want now+10m", st.ExpiresAt)
	}
}

func TestDefaultTTLIsASettingThatPersists(t *testing.T) {
	dir := t.TempDir()
	h := daemontest.New(t, daemontest.WithStateDir(dir), daemontest.WithDefaultTTL(15*time.Minute))
	if got := getSettings(t, h).DefaultTTL; got != "15m0s" {
		t.Fatalf("default_ttl = %q, want 15m0s", got)
	}

	resp, out := setSettings(t, h, map[string]any{"default_ttl": "1h"})
	if resp.StatusCode != http.StatusOK || out.DefaultTTL != "1h0m0s" {
		t.Fatalf("set default_ttl: status %d, %+v", resp.StatusCode, out)
	}
	push(t, h, map[string]any{"template": "# x"})
	if st := getStatus(t, h); st.ExpiresAt == nil || !st.ExpiresAt.Equal(daemontest.Epoch.Add(time.Hour)) {
		t.Fatalf("expires_at = %v, want epoch+1h", st.ExpiresAt)
	}

	h.Server.Close()
	h2 := daemontest.New(t, daemontest.WithStateDir(dir), daemontest.WithDefaultTTL(15*time.Minute))
	if got := getSettings(t, h2).DefaultTTL; got != "1h0m0s" {
		t.Fatalf("default_ttl after restart = %q, want the API value 1h0m0s", got)
	}
}

func TestDefaultTTLZeroOrNoneMeansPushesStay(t *testing.T) {
	for _, v := range []any{0, "none"} {
		h := daemontest.New(t, daemontest.WithDefaultTTL(15*time.Minute))
		resp, out := setSettings(t, h, map[string]any{"default_ttl": v})
		if resp.StatusCode != http.StatusOK || out.DefaultTTL != "0s" {
			t.Fatalf("default_ttl %v: status %d, %+v", v, resp.StatusCode, out)
		}
		push(t, h, map[string]any{"template": "# stays"})
		if st := getStatus(t, h); st.ExpiresAt != nil {
			t.Fatalf("default_ttl %v: expires_at = %v, want none", v, st.ExpiresAt)
		}
	}
}

func TestNegativeDefaultTTLIsRejected(t *testing.T) {
	h := daemontest.New(t)
	if resp, _ := setSettings(t, h, map[string]any{"default_ttl": "-5m"}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", resp.StatusCode)
	}
}
