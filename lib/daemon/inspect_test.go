package daemon_test

import (
	"bytes"
	"net/http"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/justmiles/epd/lib/panel"
)

type statusBody struct {
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Source    string     `json:"source"`
	PushedAt  *time.Time `json:"pushed_at"`
	ExpiresAt *time.Time `json:"expires_at"`
	HistoryID string     `json:"history_id"`
	Baseline  *struct {
		Name       string     `json:"name"`
		RenderedAt *time.Time `json:"rendered_at"`
		Error      string     `json:"error"`
		ErrorAt    *time.Time `json:"error_at"`
	} `json:"baseline"`
	Schedule *struct {
		CurrentRule *int       `json:"current_rule"`
		Baseline    string     `json:"baseline"`
		NextChange  *time.Time `json:"next_change"`
		ManualHold  bool       `json:"manual_hold"`
		HoldUntil   *time.Time `json:"hold_until"`
		Error       string     `json:"error"`
	} `json:"schedule"`
	ProviderErrors []struct {
		Name    string     `json:"name"`
		Error   string     `json:"error"`
		ErrorAt *time.Time `json:"error_at"`
	} `json:"provider_errors"`
	Panel struct {
		Width  int `json:"width"`
		Height int `json:"height"`
	} `json:"panel"`
}

func TestStatusBeforeAnythingIsShownReportsNoneAndPanelSize(t *testing.T) {
	h := daemontest.New(t, daemontest.WithPanelSize(640, 384))

	var st statusBody
	h.REST(t, http.MethodGet, "/api/v1/status", nil).JSON(t, &st)

	if st.Kind != "none" || st.PushedAt != nil {
		t.Fatalf("status = %+v, want kind none and no pushed_at", st)
	}
	if st.Panel.Width != 640 || st.Panel.Height != 384 {
		t.Fatalf("panel = %+v, want 640x384", st.Panel)
	}
}

func TestStatusDescribesTheLatestPush(t *testing.T) {
	h := daemontest.New(t)
	h.Clock.Advance(90 * time.Second)

	h.REST(t, http.MethodPost, "/api/v1/screens/markdown", map[string]any{
		"template": "# Deploy", "title": "Deploy", "source": "ci-agent",
	})
	var st statusBody
	h.REST(t, http.MethodGet, "/api/v1/status", nil).JSON(t, &st)

	want := daemontest.Epoch.Add(90 * time.Second)
	if st.Kind != "push" || st.Title != "Deploy" || st.Source != "ci-agent" {
		t.Fatalf("status = %+v, want push Deploy from ci-agent", st)
	}
	if st.PushedAt == nil || !st.PushedAt.Equal(want) {
		t.Fatalf("pushed_at = %v, want %v", st.PushedAt, want)
	}
	if st.Panel.Width != 800 || st.Panel.Height != 480 {
		t.Fatalf("panel = %+v, want 800x480", st.Panel)
	}
}

func TestDisplayReturnsTheFrameOnThePanelAsPNG(t *testing.T) {
	h := daemontest.New(t)
	h.REST(t, http.MethodPost, "/api/v1/screens/markdown", map[string]any{"template": "# On screen"})

	resp := h.REST(t, http.MethodGet, "/api/v1/display", nil)

	if ct := resp.Header.Get("Content-Type"); ct != "image/png" {
		t.Fatalf("content type = %q, want image/png", ct)
	}
	got := panel.FromImage(decodePNG(t, resp.Body), 800, 480)
	if !bytes.Equal(got.Bits, h.Panel.Last().Bits) {
		t.Fatal("display image differs from the frame on the panel")
	}
}
