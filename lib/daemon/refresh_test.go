package daemon_test

import (
	"encoding/base64"
	"image"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon"
	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/justmiles/epd/lib/panel"
)

// Pushes in these tests are spaced by the default minimum interval so each
// reaches the panel at once.
const gap = 30 * time.Second

// fullScreen is Markdown whose ink spans most of the panel.
var fullScreen = strings.Repeat("- The quick brown fox jumps over the lazy dog, again and again\n", 14)

// changed is the bounding box of the pixels that differ between a and b.
func changed(a, b *panel.Frame) image.Rectangle {
	var r image.Rectangle
	for y := 0; y < a.Height; y++ {
		for x := 0; x < a.Width; x++ {
			if a.Black(x, y) != b.Black(x, y) {
				r = r.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return r
}

func lastWrite(t *testing.T, h *daemontest.Harness) panel.Write {
	t.Helper()
	w := h.Panel.Writes()
	if len(w) == 0 {
		t.Fatal("no panel writes")
	}
	return w[len(w)-1]
}

func TestAutoRefreshUsesAPartialRefreshOfTheChangedRegionForASmallChange(t *testing.T) {
	h := daemontest.New(t)
	before := push(t, h, map[string]any{"template": "# Build 41"})
	h.Clock.Advance(gap)

	after := push(t, h, map[string]any{"template": "# Build 42"})

	w := lastWrite(t, h)
	if w.Mode != panel.Partial {
		t.Fatalf("refresh mode = %v, want partial for a small change", w.Mode)
	}
	if want := changed(before, after); w.Region != want {
		t.Fatalf("partial region = %v, want the changed area %v", w.Region, want)
	}
	if !sameFrame(w.Frame, after) {
		t.Fatal("partial write should carry the new frame")
	}
}

func TestAutoRefreshUsesAFullRefreshForALargeChange(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# Build 41"})
	h.Clock.Advance(gap)

	push(t, h, map[string]any{"template": fullScreen})

	if w := lastWrite(t, h); w.Mode != panel.Full {
		t.Fatalf("refresh mode = %v, want full for a large change", w.Mode)
	}
}

func TestAFullHintIsHonouredForASmallChange(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# Build 41"})
	h.Clock.Advance(gap)

	push(t, h, map[string]any{"template": "# Build 42", "refresh": "full"})

	if w := lastWrite(t, h); w.Mode != panel.Full {
		t.Fatalf("refresh mode = %v, want full as hinted", w.Mode)
	}
}

func TestAPartialHintIsHonouredForALargeChange(t *testing.T) {
	h := daemontest.New(t)
	before := push(t, h, map[string]any{"template": "# Build 41"})
	h.Clock.Advance(gap)

	after := push(t, h, map[string]any{"template": fullScreen, "refresh": "partial"})

	w := lastWrite(t, h)
	if w.Mode != panel.Partial || w.Region != changed(before, after) {
		t.Fatalf("write = %v %v, want a partial of the changed area as hinted", w.Mode, w.Region)
	}
}

func TestAPartialHintBecomesFullWhenGhostingIsDueToBeCleared(t *testing.T) {
	h := daemontest.New(t, daemontest.WithRefreshTuning(daemon.RefreshTuning{FullEvery: 2, FullMaxAge: time.Hour}))
	push(t, h, map[string]any{"template": "# Build 40"})
	for i, want := range []panel.RefreshMode{panel.Partial, panel.Partial, panel.Full, panel.Partial} {
		h.Clock.Advance(gap)
		push(t, h, map[string]any{"template": "# Build " + string(rune('1'+i)), "refresh": "partial"})
		if w := lastWrite(t, h); w.Mode != want {
			t.Fatalf("partial-hinted update %d: refresh mode = %v, want %v (full after FullEvery=2 partials)", i+1, w.Mode, want)
		}
	}

	h.Clock.Advance(time.Hour)
	push(t, h, map[string]any{"template": "# Build 9", "refresh": "partial"})
	if w := lastWrite(t, h); w.Mode != panel.Full {
		t.Fatalf("refresh mode = %v, want full for a partial hint once the last full is FullMaxAge old", w.Mode)
	}
}

func TestAFullHintSurvivesCoalescing(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# Build 41"})
	push(t, h, map[string]any{"template": "# Build 42", "refresh": "full"}) // waits out the interval
	last := push(t, h, map[string]any{"template": "# Build 43"})            // replaces it

	h.Clock.Advance(gap)

	writes := h.Panel.Writes()
	if len(writes) != 2 || !sameFrame(writes[1].Frame, last) || writes[1].Mode != panel.Full {
		t.Fatalf("writes = %v, want the newest frame with the coalesced full hint kept", modes(writes))
	}
}

func TestAFullRefreshIsForcedAfterTenConsecutivePartials(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# Build 0"})

	for i := 1; i <= 11; i++ {
		h.Clock.Advance(gap)
		push(t, h, map[string]any{"template": "# Build " + string(rune('0'+i%10))})
		want := panel.Partial
		if i == 11 {
			want = panel.Full
		}
		if w := lastWrite(t, h); w.Mode != want {
			t.Fatalf("update %d: refresh mode = %v, want %v", i, w.Mode, want)
		}
	}
	h.Clock.Advance(gap)
	push(t, h, map[string]any{"template": "# Build 2"})
	if w := lastWrite(t, h); w.Mode != panel.Partial {
		t.Fatalf("after the forced full the count restarts; got %v", w.Mode)
	}
}

func TestAFullRefreshIsForcedOnceTheLastFullIsTooOld(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# Build 41"})
	h.Clock.Advance(gap)
	push(t, h, map[string]any{"template": "# Build 42"})
	if w := lastWrite(t, h); w.Mode != panel.Partial {
		t.Fatalf("refresh mode = %v, want partial", w.Mode)
	}

	h.Clock.Advance(4 * time.Hour)
	push(t, h, map[string]any{"template": "# Build 43"})

	if w := lastWrite(t, h); w.Mode != panel.Full {
		t.Fatalf("refresh mode = %v, want full 4h after the last full refresh", w.Mode)
	}
}

func TestRefreshTuningIsConfigurable(t *testing.T) {
	h := daemontest.New(t, daemontest.WithRefreshTuning(daemon.RefreshTuning{FullEvery: 1, FullMaxAge: time.Hour}))
	push(t, h, map[string]any{"template": "# Build 41"})
	h.Clock.Advance(gap)
	push(t, h, map[string]any{"template": "# Build 42"})
	h.Clock.Advance(gap)
	push(t, h, map[string]any{"template": "# Build 43"})

	writes := h.Panel.Writes()
	if len(writes) != 3 || writes[1].Mode != panel.Partial || writes[2].Mode != panel.Full {
		t.Fatalf("modes = %v, want full, partial, full with FullEvery=1", modes(writes))
	}
	h.Clock.Advance(time.Hour)
	push(t, h, map[string]any{"template": "# Build 44"})
	if w := lastWrite(t, h); w.Mode != panel.Full {
		t.Fatalf("refresh mode = %v, want full after the 1h max age", w.Mode)
	}
}

func TestAnUnknownRefreshHintIsRejected(t *testing.T) {
	h := daemontest.New(t)

	resp := h.REST(t, http.MethodPost, "/api/v1/screens/markdown", map[string]any{"template": "# Hi", "refresh": "fast"})

	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(resp.Body), "auto, partial or full") {
		t.Fatalf("status %d body %s, want 400 naming the valid hints", resp.StatusCode, resp.Body)
	}
	if len(h.Panel.Writes()) != 0 {
		t.Fatal("nothing should be displayed")
	}
}

func TestMCPShowMarkdownTakesARefreshHint(t *testing.T) {
	h := daemontest.New(t)
	c := h.MCP(t)
	daemontest.CallTool(t, c, "show_markdown", map[string]any{"template": "# Build 41"})
	h.Clock.Advance(gap)

	res := daemontest.CallTool(t, c, "show_markdown", map[string]any{"template": "# Build 42", "refresh": "full"})

	if res.IsError {
		t.Fatalf("show_markdown failed: %s", textContent(res))
	}
	if w := lastWrite(t, h); w.Mode != panel.Full {
		t.Fatalf("refresh mode = %v, want full as hinted over MCP", w.Mode)
	}
}

func TestShowImageTakesARefreshHintOverRESTAndMCP(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# Chart"})
	h.Clock.Advance(gap)
	b64 := base64.StdEncoding.EncodeToString(rampPNG(t, 400, 200))

	resp := h.REST(t, http.MethodPost, "/api/v1/screens/image", map[string]any{"png": b64, "refresh": "partial"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d body %s", resp.StatusCode, resp.Body)
	}
	if w := lastWrite(t, h); w.Mode != panel.Partial {
		t.Fatalf("refresh mode = %v, want partial as hinted for a full-screen image", w.Mode)
	}

	h.Clock.Advance(gap)
	res := daemontest.CallTool(t, h.MCP(t), "show_image", map[string]any{"png": b64, "refresh": "full"})
	if res.IsError {
		t.Fatalf("show_image failed: %s", textContent(res))
	}
	if w := lastWrite(t, h); w.Mode != panel.Full {
		t.Fatalf("refresh mode = %v, want full as hinted over MCP", w.Mode)
	}

	bad := h.REST(t, http.MethodPost, "/api/v1/screens/image", map[string]any{"png": b64, "refresh": "slow"})
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown hint: status %d, want 400", bad.StatusCode)
	}
}

func modes(ws []panel.Write) []panel.RefreshMode {
	var out []panel.RefreshMode
	for _, w := range ws {
		out = append(out, w.Mode)
	}
	return out
}

func TestPushingTheFrameAlreadyShowingLeavesThePanelAloneUnlessFullIsAsked(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# Same"})
	h.Clock.Advance(gap)

	push(t, h, map[string]any{"template": "# Same", "title": "again"})
	if n := len(h.Panel.Writes()); n != 1 {
		t.Fatalf("panel writes = %d, want 1: nothing changed", n)
	}
	if st := getStatus(t, h); st.Title != "again" {
		t.Fatalf("status should still describe the new push, got %+v", st)
	}

	push(t, h, map[string]any{"template": "# Same", "refresh": "full"})
	if w := h.Panel.Writes(); len(w) != 2 || w[1].Mode != panel.Full {
		t.Fatalf("writes = %v, want an explicit full refresh to redraw", modes(w))
	}
}

func TestTheFirstWriteAfterStartIsAlwaysFull(t *testing.T) {
	h := daemontest.New(t)

	push(t, h, map[string]any{"template": "# Hi", "refresh": "partial"})

	if w := lastWrite(t, h); w.Mode != panel.Full {
		t.Fatalf("refresh mode = %v, want full: what is on the panel is unknown at start", w.Mode)
	}
}
