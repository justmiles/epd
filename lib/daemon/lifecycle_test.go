package daemon_test

import (
	"bytes"
	"net/http"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/justmiles/epd/lib/panel"
)

// push shows markdown over REST and returns the frame it rendered.
func push(t *testing.T, h *daemontest.Harness, body map[string]any) *panel.Frame {
	t.Helper()
	resp := h.REST(t, http.MethodPost, "/api/v1/screens/markdown", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("push: status %d, body %s", resp.StatusCode, resp.Body)
	}
	var out struct {
		ImagePNG []byte `json:"image_png"`
	}
	resp.JSON(t, &out)
	return panel.FromImage(decodePNG(t, out.ImagePNG), h.Panel.Width(), h.Panel.Height())
}

func getStatus(t *testing.T, h *daemontest.Harness) statusBody {
	t.Helper()
	var st statusBody
	h.REST(t, http.MethodGet, "/api/v1/status", nil).JSON(t, &st)
	return st
}

func isBlank(f *panel.Frame) bool { return f != nil && countBlack(f) == 0 }

func sameFrame(a, b *panel.Frame) bool { return a != nil && b != nil && bytes.Equal(a.Bits, b.Bits) }

func TestPushWithTTLReturnsToTheBaselineSlotWhenItExpires(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# Deploy running", "ttl": "60s"})

	st := getStatus(t, h)
	want := daemontest.Epoch.Add(60 * time.Second)
	if st.Kind != "push" || st.ExpiresAt == nil || !st.ExpiresAt.Equal(want) {
		t.Fatalf("status = %+v, want push expiring at %v", st, want)
	}

	h.Clock.Advance(59 * time.Second)
	if n := len(h.Panel.Writes()); n != 1 {
		t.Fatalf("panel writes before expiry = %d, want 1", n)
	}
	h.Clock.Advance(time.Second)

	if !isBlank(h.Panel.Last()) {
		t.Fatal("panel should show the (blank) baseline slot after the push expired")
	}
	if st := getStatus(t, h); st.Kind != "none" || st.ExpiresAt != nil {
		t.Fatalf("status after expiry = %+v, want kind none", st)
	}
}

func TestPushWithoutTTLStaysIndefinitely(t *testing.T) {
	h := daemontest.New(t)
	f := push(t, h, map[string]any{"template": "# Important"})

	h.Clock.Advance(30 * 24 * time.Hour)

	if n := len(h.Panel.Writes()); n != 1 || !sameFrame(h.Panel.Last(), f) {
		t.Fatalf("panel writes = %d; push without TTL should stay", n)
	}
	if st := getStatus(t, h); st.Kind != "push" || st.ExpiresAt != nil {
		t.Fatalf("status = %+v, want push with no expiry", st)
	}
}

func TestTTLAcceptsSeconds(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# Short", "ttl": 90})

	if st := getStatus(t, h); st.ExpiresAt == nil || !st.ExpiresAt.Equal(daemontest.Epoch.Add(90*time.Second)) {
		t.Fatalf("expires_at = %v, want epoch+90s", st.ExpiresAt)
	}
}

func TestInvalidTTLIsRejected(t *testing.T) {
	h := daemontest.New(t)
	for _, ttl := range []any{"soon", "-5m", -30} {
		resp := h.REST(t, http.MethodPost, "/api/v1/screens/markdown", map[string]any{"template": "# x", "ttl": ttl})
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("ttl %v: status %d, want 400", ttl, resp.StatusCode)
		}
	}
	if n := len(h.Panel.Writes()); n != 0 {
		t.Fatalf("panel writes = %d, want 0", n)
	}
}
