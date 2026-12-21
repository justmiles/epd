package daemon_test

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"strconv"
	"strings"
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

func TestRESTShowMarkdownReturnsTheRenderedImage(t *testing.T) {
	h := daemontest.New(t)

	resp := h.REST(t, http.MethodPost, "/api/v1/screens/markdown", map[string]any{"template": "# Hello"})

	var body struct {
		ImagePNG []byte `json:"image_png"`
	}
	resp.JSON(t, &body)
	img := decodePNG(t, body.ImagePNG)
	if got := panel.FromImage(img, 800, 480); !bytes.Equal(got.Bits, h.Panel.Last().Bits) {
		t.Fatal("returned image differs from the frame sent to the panel")
	}
}

func TestRESTShowMarkdownRejectsContentTallerThanThePanel(t *testing.T) {
	h := daemontest.New(t)
	tall := strings.Repeat("- line\n", 200)

	resp := h.REST(t, http.MethodPost, "/api/v1/screens/markdown", map[string]any{"template": tall})

	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body = %s", resp.StatusCode, resp.Body)
	}
	var body struct {
		Error      string `json:"error"`
		OverflowPx int    `json:"overflow_px"`
		PreviewPNG []byte `json:"preview_png"`
	}
	resp.JSON(t, &body)
	preview := decodePNG(t, body.PreviewPNG)
	if body.OverflowPx <= 0 {
		t.Fatalf("overflow_px = %d, want > 0", body.OverflowPx)
	}
	if got := preview.Bounds().Dy(); got != 480+body.OverflowPx {
		t.Fatalf("preview height = %d, want panel height + overflow = %d", got, 480+body.OverflowPx)
	}
	if !strings.Contains(body.Error, strconv.Itoa(body.OverflowPx)+"px") {
		t.Fatalf("error %q does not state the overflow in px", body.Error)
	}
	if n := len(h.Panel.Writes()); n != 0 {
		t.Fatalf("panel received %d writes, want 0", n)
	}
}

func decodePNG(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("not a PNG: %v", err)
	}
	return img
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
