package render_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/render"
)

// upstream serves a gradient PNG at /ramp.png and counts requests.
func upstream(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	ramp := gradientPNG(t, 128, 32)
	mux := http.NewServeMux()
	mux.HandleFunc("/ramp.png", func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(ramp)
	})
	mux.HandleFunc("/slow.png", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	})
	ts := httptest.NewTLSServer(mux)
	t.Cleanup(ts.Close)
	return ts, &hits
}

func TestGoldenHTTPSImageIsFetchedAndDithered(t *testing.T) {
	ts, _ := upstream(t)
	r := render.New(render.WithHTTPClient(ts.Client()))

	res, err := r.Markdown("Chart: !["+"ramp]("+ts.URL+"/ramp.png){width=256}", 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(ts.URL, "https://") {
		t.Fatalf("upstream is not https: %s", ts.URL)
	}
	assertGolden(t, "https-gradient", res.Frame)
}

func TestHTTPSImagesAreCached(t *testing.T) {
	ts, hits := upstream(t)
	r := render.New(render.WithHTTPClient(ts.Client()))
	md := "![ramp](" + ts.URL + "/ramp.png)"

	for i := 0; i < 2; i++ {
		if _, err := r.Markdown(md, 800, 480); err != nil {
			t.Fatal(err)
		}
	}

	if n := hits.Load(); n != 1 {
		t.Fatalf("upstream fetched %d times, want 1 (cached)", n)
	}
}

func TestHTTPSFetchFailureIsAClearError(t *testing.T) {
	ts, _ := upstream(t)
	r := render.New(render.WithHTTPClient(ts.Client()))

	_, err := r.Markdown("![x]("+ts.URL+"/missing.png)", 800, 480)

	var imgErr *render.ImageError
	if !errors.As(err, &imgErr) || !strings.Contains(err.Error(), "404") {
		t.Fatalf("err = %v, want an ImageError reporting HTTP 404", err)
	}
}

func TestHTTPSFetchTimesOut(t *testing.T) {
	ts, _ := upstream(t)
	r := render.New(render.WithHTTPClient(ts.Client()), render.WithFetchTimeout(50*time.Millisecond))

	start := time.Now()
	_, err := r.Markdown("![x]("+ts.URL+"/slow.png)", 800, 480)

	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v, want a timeout error", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("fetch was not bounded by the timeout")
	}
}

func TestPlainHTTPImagesAreRejected(t *testing.T) {
	r := render.New()

	_, err := r.Markdown("![x](http://example.com/a.png)", 800, 480)

	if err == nil || !strings.Contains(err.Error(), `unsupported image scheme "http"`) {
		t.Fatalf("err = %v, want http: rejected", err)
	}
}
