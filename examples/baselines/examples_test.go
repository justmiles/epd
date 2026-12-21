// Package baselines_test installs every example baseline through the REST
// API, exactly as its README describes, against an in-process server whose
// upstreams (Tududi, Open-Meteo) are httptest fixtures, and compares the
// rendered screen with a golden image.
//
// Regenerate goldens on purpose only: go test ./examples/baselines -update
package baselines_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/justmiles/epd/lib/panel"
	"github.com/justmiles/epd/lib/providers"
)

var update = flag.Bool("update", false, "rewrite golden images in testdata/golden")

// Placeholders in the example provider files, replaced with the fixture
// server before installing.
const (
	tududiURLPlaceholder   = "https://tududi.example.com"
	tududiTokenPlaceholder = "YOUR_TUDUDI_API_TOKEN"
	fixtureToken           = "fixture-token"
)

// upstreams serves the Tududi API and Open-Meteo from testdata fixtures.
func upstreams(t *testing.T) (tududi string, weather providers.Endpoints) {
	t.Helper()
	serve := func(file string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			data, err := os.ReadFile(filepath.Join("testdata", file))
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(data)
		}
	}
	tmux := http.NewServeMux()
	for path, file := range map[string]string{"/api/v1/tasks": "tududi-tasks.json", "/api/v1/projects": "tududi-projects.json"} {
		h := serve(file)
		tmux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+fixtureToken {
				http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			h(w, r)
		})
	}
	ts := httptest.NewServer(tmux)
	t.Cleanup(ts.Close)

	wmux := http.NewServeMux()
	wmux.HandleFunc("GET /v1/forecast", serve("open-meteo-forecast.json"))
	wmux.HandleFunc("GET /v1/search", serve("open-meteo-geocode.json"))
	ws := httptest.NewServer(wmux)
	t.Cleanup(ws.Close)
	return ts.URL, providers.Endpoints{OpenMeteo: ws.URL, Geocoding: ws.URL}
}

// server is a fresh display server set to the examples' timezone. Its
// clock is daemontest.Epoch: Friday 2 January 2026, 09:04 in Chicago.
func server(t *testing.T) (*daemontest.Harness, string) {
	t.Helper()
	tududi, weather := upstreams(t)
	h := daemontest.New(t, daemontest.WithProviderEndpoints(weather))
	if resp := h.REST(t, http.MethodPatch, "/api/v1/settings", map[string]any{"timezone": "America/Chicago"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("set timezone: status %d, body %s", resp.StatusCode, resp.Body)
	}
	return h, tududi
}

// install follows the example README: PUT each providers/<name>.json, then
// save and activate the template. edit may adjust the template first (as
// a user setting a template variable would). It returns the screen shown.
func install(t *testing.T, h *daemontest.Harness, tududi, example string, edit func(string) string) []byte {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(example, "providers", "*.json"))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		body := strings.NewReplacer(tududiURLPlaceholder, tududi, tududiTokenPlaceholder, fixtureToken).Replace(string(data))
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		resp := h.REST(t, http.MethodPut, "/api/v1/providers/"+name, rawJSON(body))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("set provider %s: status %d, body %s", name, resp.StatusCode, resp.Body)
		}
		var data2 struct {
			Error string `json:"error"`
			Stale bool   `json:"stale"`
		}
		h.REST(t, http.MethodGet, "/api/v1/providers/"+name+"/data", nil).JSON(t, &data2)
		if data2.Error != "" || data2.Stale {
			t.Fatalf("provider %s: fetch failed: %s", name, data2.Error)
		}
	}

	src, err := os.ReadFile(filepath.Join(example, "template.md"))
	if err != nil {
		t.Fatal(err)
	}
	tmpl := string(src)
	if edit != nil {
		tmpl = edit(tmpl)
	}
	resp := h.REST(t, http.MethodPut, "/api/v1/baselines/"+example, map[string]any{"template": tmpl})
	if resp.StatusCode != http.StatusOK {
		var rejected struct {
			PreviewPNG []byte `json:"preview_png"`
		}
		_ = json.Unmarshal(resp.Body, &rejected)
		if len(rejected.PreviewPNG) > 0 {
			_ = os.WriteFile(filepath.Join("testdata", "golden", t.Name()+".actual.png"), rejected.PreviewPNG, 0o644)
		}
		t.Fatalf("save baseline %s: status %d, body %.300s", example, resp.StatusCode, resp.Body)
	}
	var saved struct {
		Warnings []string `json:"warnings"`
	}
	resp.JSON(t, &saved)
	if len(saved.Warnings) > 0 {
		t.Fatalf("save baseline %s: warnings %v", example, saved.Warnings)
	}

	resp = h.REST(t, http.MethodPost, "/api/v1/baselines/"+example+"/activate", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate %s: status %d, body %.300s", example, resp.StatusCode, resp.Body)
	}
	var shown struct {
		ImagePNG []byte `json:"image_png"`
	}
	resp.JSON(t, &shown)
	return shown.ImagePNG
}

// rawJSON sends a file's JSON as the request body unchanged.
type rawJSON string

func (r rawJSON) MarshalJSON() ([]byte, error) { return []byte(r), nil }

func TestTasksWeatherCalendarGroupsActiveTasksByProject(t *testing.T) {
	h, tududi := server(t)
	got := install(t, h, tududi, "tasks-weather-calendar", nil)
	assertGolden(t, "tasks-weather-calendar", got)
}

func TestTasksWeatherCalendarProjectFilterShowsOneProject(t *testing.T) {
	h, tududi := server(t)
	got := install(t, h, tududi, "tasks-weather-calendar", func(s string) string {
		out := strings.Replace(s, `{{- $project := "" -}}`, `{{- $project := "home" -}}`, 1)
		if out == s {
			t.Fatal(`template has no {{- $project := "" -}} line to set`)
		}
		return out
	})
	assertGolden(t, "tasks-weather-calendar-project", got)
}

func TestNotice(t *testing.T) {
	h, tududi := server(t)
	assertGolden(t, "notice", install(t, h, tududi, "notice", nil))
}

func TestClockWeather(t *testing.T) {
	h, tududi := server(t)
	assertGolden(t, "clock-weather", install(t, h, tududi, "clock-weather", nil))
}

// assertGolden compares a screen with testdata/golden/<name>.png as 1-bit
// frames. With -update it rewrites the golden; on mismatch the actual
// screen is written next to it as <name>.actual.png.
func assertGolden(t *testing.T, name string, pngData []byte) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name+".png")
	if *update {
		if err := os.WriteFile(path, pngData, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden %s missing (run with -update to create): %v", path, err)
	}
	if !bytes.Equal(frame(t, want).Bits, frame(t, pngData).Bits) {
		actual := filepath.Join("testdata", "golden", name+".actual.png")
		_ = os.WriteFile(actual, pngData, 0o644)
		t.Fatalf("screen differs from golden %s; actual written to %s (rerun with -update if intended)", path, actual)
	}
}

func frame(t *testing.T, data []byte) *panel.Frame {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	return panel.FromImage(img, b.Dx(), b.Dy())
}
