package daemon_test

import (
	"net/http"
	"testing"

	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/justmiles/epd/lib/panel"
)

func TestRESTShowMarkdownSendsOneFullRefreshToThePanel(t *testing.T) {
	h := daemontest.New(t)

	resp := h.REST(t, http.MethodPost, "/api/v1/screens/markdown", map[string]any{
		"template": "# Build passed\n\n| Service | Status |\n|---|---|\n| API | up |\n",
		"title":    "CI",
		"source":   "test",
	})

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, resp.Body)
	}
	writes := h.Panel.Writes()
	if len(writes) != 1 {
		t.Fatalf("panel received %d writes, want 1", len(writes))
	}
	if writes[0].Mode != panel.Full {
		t.Fatalf("refresh mode = %v, want full", writes[0].Mode)
	}
	if countBlack(writes[0].Frame) == 0 {
		t.Fatal("frame has no ink; markdown was not rendered")
	}
}

func countBlack(f *panel.Frame) int {
	n := 0
	for y := 0; y < f.Height; y++ {
		for x := 0; x < f.Width; x++ {
			if f.Black(x, y) {
				n++
			}
		}
	}
	return n
}
