package daemon_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/justmiles/epd/lib/panel"
)

// rampPNG is a horizontal white-to-black gradient.
func rampPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetGray(x, y, color.Gray{Y: uint8(255 - x*255/(w-1))})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// rowTransitions counts black/white changes along the middle row.
func rowTransitions(f *panel.Frame) int {
	n, y := 0, f.Height/2
	for x := 1; x < f.Width; x++ {
		if f.Black(x, y) != f.Black(x-1, y) {
			n++
		}
	}
	return n
}

func imageUpstream(t *testing.T, body []byte) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/chart.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(body)
	})
	ts := httptest.NewTLSServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

func TestRESTShowImageDisplaysABase64PNGDithered(t *testing.T) {
	h := daemontest.New(t)

	resp := h.REST(t, http.MethodPost, "/api/v1/screens/image", map[string]any{
		"png":   rampPNG(t, 400, 200), // []byte marshals as base64
		"title": "chart",
	})

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, resp.Body)
	}
	if n := len(h.Panel.Writes()); n != 1 {
		t.Fatalf("panel received %d writes, want 1", n)
	}
	if n := rowTransitions(h.Panel.Last()); n < 40 {
		t.Fatalf("%d transitions along the middle row, want a dither pattern", n)
	}
	var body struct {
		Status   statusBody `json:"status"`
		ImagePNG []byte     `json:"image_png"`
	}
	resp.JSON(t, &body)
	if body.Status.Kind != "push" || body.Status.Title != "chart" {
		t.Fatalf("status = %+v", body.Status)
	}
	if !bytes.Equal(panel.FromImage(decodePNG(t, body.ImagePNG), 800, 480).Bits, h.Panel.Last().Bits) {
		t.Fatal("returned image differs from the panel frame")
	}
}

func TestRESTShowImageWithoutDitherIsThresholded(t *testing.T) {
	h := daemontest.New(t)

	resp := h.REST(t, http.MethodPost, "/api/v1/screens/image", map[string]any{
		"png":    rampPNG(t, 400, 200),
		"dither": false,
	})

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, resp.Body)
	}
	if n := rowTransitions(h.Panel.Last()); n > 4 {
		t.Fatalf("%d transitions along the middle row, want a hard threshold", n)
	}
}

func TestRESTShowImageFetchesAURL(t *testing.T) {
	ts := imageUpstream(t, rampPNG(t, 400, 200))
	h := daemontest.New(t, daemontest.WithHTTPClient(ts.Client()))

	resp := h.REST(t, http.MethodPost, "/api/v1/screens/image", map[string]any{"url": ts.URL + "/chart.png"})

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, resp.Body)
	}
	if n := rowTransitions(h.Panel.Last()); n < 40 {
		t.Fatalf("%d transitions, want the fetched image dithered", n)
	}
}

func TestRESTShowImageRejectsBadArguments(t *testing.T) {
	ts := imageUpstream(t, rampPNG(t, 10, 10))
	h := daemontest.New(t, daemontest.WithHTTPClient(ts.Client()))

	for name, body := range map[string]map[string]any{
		"neither png nor url": {"title": "x"},
		"both png and url":    {"png": rampPNG(t, 10, 10), "url": ts.URL + "/chart.png"},
		"not an image":        {"png": []byte("hello")},
		"url not found":       {"url": ts.URL + "/missing.png"},
		"plain http url":      {"url": "http://example.com/a.png"},
	} {
		resp := h.REST(t, http.MethodPost, "/api/v1/screens/image", body)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400; body = %s", name, resp.StatusCode, resp.Body)
		}
	}
	if n := len(h.Panel.Writes()); n != 0 {
		t.Fatalf("panel received %d writes, want 0", n)
	}
}

func TestMCPShowImageDisplaysBase64AndURL(t *testing.T) {
	ts := imageUpstream(t, rampPNG(t, 400, 200))
	h := daemontest.New(t, daemontest.WithHTTPClient(ts.Client()))
	c := h.MCP(t)

	res := daemontest.CallTool(t, c, "show_image", map[string]any{
		"png": base64.StdEncoding.EncodeToString(rampPNG(t, 400, 200)), "title": "b64",
	})
	if res.IsError {
		t.Fatalf("show_image (png) failed: %+v", res.Content)
	}
	if !bytes.Equal(panel.FromImage(decodePNG(t, imageContent(t, res)), 800, 480).Bits, h.Panel.Last().Bits) {
		t.Fatal("show_image image differs from the panel frame")
	}

	h.Clock.Advance(time.Minute) // past the minimum interval between panel writes
	res = daemontest.CallTool(t, c, "show_image", map[string]any{"url": ts.URL + "/chart.png", "dither": false})
	if res.IsError {
		t.Fatalf("show_image (url) failed: %+v", res.Content)
	}
	if n := len(h.Panel.Writes()); n != 2 {
		t.Fatalf("panel received %d writes, want 2", n)
	}
}

func TestShowImageHasTTLAndHistoryLikeShowMarkdown(t *testing.T) {
	h := daemontest.New(t)

	resp := h.REST(t, http.MethodPost, "/api/v1/screens/image", map[string]any{
		"png": rampPNG(t, 100, 50), "title": "chart", "ttl": "60s",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, resp.Body)
	}

	var hist struct {
		Entries []struct {
			Kind  string `json:"kind"`
			Title string `json:"title"`
		} `json:"entries"`
	}
	h.REST(t, http.MethodGet, "/api/v1/history", nil).JSON(t, &hist)
	if len(hist.Entries) != 1 || hist.Entries[0].Kind != "image" || hist.Entries[0].Title != "chart" {
		t.Fatalf("history = %+v, want one image entry", hist.Entries)
	}

	h.Clock.Advance(60 * time.Second)
	if !isBlank(h.Panel.Last()) || getStatus(t, h).Kind != "none" {
		t.Fatal("image push did not expire back to the baseline slot after its TTL")
	}
}

func TestShowMarkdownImageProblemsAreCallerErrors(t *testing.T) {
	h := daemontest.New(t)

	resp := h.REST(t, http.MethodPost, "/api/v1/screens/markdown", map[string]any{"template": "![x](icon:nope)"})

	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(resp.Body), "unknown icon") {
		t.Fatalf("status = %d, body = %s; want 400 naming the unknown icon", resp.StatusCode, resp.Body)
	}
}
