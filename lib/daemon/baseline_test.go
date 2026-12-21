package daemon_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/justmiles/epd/lib/panel"
)

type previewBody struct {
	ImagePNG   []byte   `json:"image_png"`
	OverflowPx int      `json:"overflow_px"`
	Warnings   []string `json:"warnings"`
	Error      string   `json:"error"`
}

func preview(t *testing.T, h *daemontest.Harness, template string) (*daemontest.Response, previewBody) {
	t.Helper()
	resp := h.REST(t, http.MethodPost, "/api/v1/baselines/preview", map[string]any{"template": template})
	var out previewBody
	resp.JSON(t, &out)
	return resp, out
}

type baselineRow struct {
	Name     string    `json:"name"`
	Template string    `json:"template"`
	Active   bool      `json:"active"`
	SavedAt  time.Time `json:"saved_at"`
}

type baselinesBody struct {
	Active    string        `json:"active"`
	Baselines []baselineRow `json:"baselines"`
}

func listBaselines(t *testing.T, h *daemontest.Harness) baselinesBody {
	t.Helper()
	resp := h.REST(t, http.MethodGet, "/api/v1/baselines", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list baselines: status %d, body %s", resp.StatusCode, resp.Body)
	}
	var out baselinesBody
	resp.JSON(t, &out)
	return out
}

// literalFrame renders md as a plain push on a scratch server: the
// independent oracle for what a template should have produced.
func literalFrame(t *testing.T, md string) *panel.Frame {
	t.Helper()
	return push(t, daemontest.New(t), map[string]any{"template": md})
}

func TestRenderPreviewExecutesTheTemplateWithTimeData(t *testing.T) {
	h := daemontest.New(t)

	resp, out := preview(t, h, "# {{ .time.now.Format \"2006-01-02 15:04\" }} {{ .time.timezone }}")

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, resp.Body)
	}
	got := panel.FromImage(decodePNG(t, out.ImagePNG), 800, 480)
	if !sameFrame(got, literalFrame(t, "# 2026-01-02 15:04 UTC")) {
		t.Fatal("preview does not match the expected rendering")
	}
}

func TestRenderPreviewDoesNotTouchThePanelOrState(t *testing.T) {
	h := daemontest.New(t)

	preview(t, h, "# Just looking")

	if n := len(h.Panel.Writes()); n != 0 {
		t.Fatalf("panel writes = %d, want 0", n)
	}
	if st := getStatus(t, h); st.Kind != "none" {
		t.Fatalf("status kind = %q, want none", st.Kind)
	}
	if n := len(listHistory(t, h)); n != 0 {
		t.Fatalf("history has %d entries, want 0", n)
	}
	if n := len(listBaselines(t, h).Baselines); n != 0 {
		t.Fatalf("baselines = %d, want 0", n)
	}
}

func TestRenderPreviewReportsOverflowAsAWarningWithTheFullImage(t *testing.T) {
	h := daemontest.New(t)

	resp, out := preview(t, h, "{{ range until 200 }}- line {{ . }}\n{{ end }}")

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, resp.Body)
	}
	if out.OverflowPx <= 0 {
		t.Fatalf("overflow_px = %d, want > 0", out.OverflowPx)
	}
	if len(out.Warnings) == 0 || !strings.Contains(strings.Join(out.Warnings, " "), "px") {
		t.Fatalf("warnings = %q, want an overflow warning", out.Warnings)
	}
	if b := decodePNG(t, out.ImagePNG).Bounds(); b.Dy() <= 480 {
		t.Fatalf("preview height = %d, want the natural (taller) height", b.Dy())
	}
}

func TestRenderPreviewWarnsAboutMissingValues(t *testing.T) {
	h := daemontest.New(t)

	_, out := preview(t, h, "# {{ .nosuchprovider.temp }}")

	if !strings.Contains(strings.Join(out.Warnings, " "), "no value") {
		t.Fatalf("warnings = %q, want a missing-value warning", out.Warnings)
	}
}

func TestRenderPreviewRejectsTemplateErrorsWithTheLineNumber(t *testing.T) {
	h := daemontest.New(t)

	resp, out := preview(t, h, "# Title\n\n{{ if }}\n")

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", resp.StatusCode)
	}
	if !strings.Contains(out.Error, ":3:") {
		t.Fatalf("error = %q, want line 3", out.Error)
	}
}

func saveBaseline(t *testing.T, h *daemontest.Harness, name, template string) *daemontest.Response {
	t.Helper()
	return h.REST(t, http.MethodPut, "/api/v1/baselines/"+name, map[string]any{"template": template})
}

func mustSaveBaseline(t *testing.T, h *daemontest.Harness, name, template string) {
	t.Helper()
	if resp := saveBaseline(t, h, name, template); resp.StatusCode != http.StatusOK {
		t.Fatalf("save %s: status %d, body %s", name, resp.StatusCode, resp.Body)
	}
}

func activate(t *testing.T, h *daemontest.Harness, name string) *daemontest.Response {
	t.Helper()
	return h.REST(t, http.MethodPost, "/api/v1/baselines/"+name+"/activate", nil)
}

func mustActivate(t *testing.T, h *daemontest.Harness, name string) {
	t.Helper()
	if resp := activate(t, h, name); resp.StatusCode != http.StatusOK {
		t.Fatalf("activate %s: status %d, body %s", name, resp.StatusCode, resp.Body)
	}
}

func TestSaveBaselineStoresItWithoutShowingIt(t *testing.T) {
	h := daemontest.New(t)

	mustSaveBaseline(t, h, "focus", "# Focus")

	if n := len(h.Panel.Writes()); n != 0 {
		t.Fatalf("panel writes = %d, want 0 (saving is not activating)", n)
	}
	list := listBaselines(t, h)
	if len(list.Baselines) != 1 || list.Baselines[0].Name != "focus" || list.Baselines[0].Template != "# Focus" ||
		list.Baselines[0].Active || list.Active != "" || !list.Baselines[0].SavedAt.Equal(daemontest.Epoch) {
		t.Fatalf("list = %+v", list)
	}
}

func TestSaveBaselineRejectsTemplateErrorsWithTheLineNumber(t *testing.T) {
	h := daemontest.New(t)

	resp := saveBaseline(t, h, "broken", "# Title\n{{ .time.now | nosuchfunc }}")

	var body previewBody
	resp.JSON(t, &body)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(body.Error, ":2:") {
		t.Fatalf("status %d, error %q; want 400 with line 2", resp.StatusCode, body.Error)
	}
	if n := len(listBaselines(t, h).Baselines); n != 0 {
		t.Fatalf("a rejected baseline was stored (%d baselines)", n)
	}
}

func TestSaveBaselineRejectsOverflowingOutput(t *testing.T) {
	h := daemontest.New(t)

	resp := saveBaseline(t, h, "long", "{{ range until 200 }}- item {{ . }}\n{{ end }}")

	var body struct {
		OverflowPx int    `json:"overflow_px"`
		PreviewPNG []byte `json:"preview_png"`
	}
	resp.JSON(t, &body)
	if resp.StatusCode != http.StatusUnprocessableEntity || body.OverflowPx <= 0 || len(body.PreviewPNG) == 0 {
		t.Fatalf("status %d, overflow %d; want 422 with overflow and preview", resp.StatusCode, body.OverflowPx)
	}
	if n := len(listBaselines(t, h).Baselines); n != 0 {
		t.Fatalf("a rejected baseline was stored (%d baselines)", n)
	}
}

func TestSaveBaselineRejectsBadNames(t *testing.T) {
	h := daemontest.New(t)
	if resp := saveBaseline(t, h, "has%20space", "# x"); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", resp.StatusCode)
	}
}

func TestActivateBaselineShowsIt(t *testing.T) {
	h := daemontest.New(t)
	mustSaveBaseline(t, h, "focus", "# Focus mode")

	mustActivate(t, h, "focus")

	if !sameFrame(h.Panel.Last(), literalFrame(t, "# Focus mode")) {
		t.Fatal("panel does not show the activated baseline")
	}
	st := getStatus(t, h)
	if st.Kind != "baseline" || st.Baseline == nil || st.Baseline.Name != "focus" || st.Baseline.Error != "" {
		t.Fatalf("status = %+v", st)
	}
	if list := listBaselines(t, h); list.Active != "focus" || !list.Baselines[0].Active {
		t.Fatalf("list = %+v", list)
	}
}

func TestActivateUnknownBaselineIsNotFound(t *testing.T) {
	h := daemontest.New(t)
	if resp := activate(t, h, "nope"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status %d, want 404", resp.StatusCode)
	}
}

func TestActivateReplacesAPush(t *testing.T) {
	h := daemontest.New(t, daemontest.WithMinInterval(time.Second))
	mustSaveBaseline(t, h, "focus", "# Focus mode")
	push(t, h, map[string]any{"template": "# Pushed", "ttl": "1h"})
	h.Clock.Advance(time.Second)

	mustActivate(t, h, "focus")

	if !sameFrame(h.Panel.Last(), literalFrame(t, "# Focus mode")) || getStatus(t, h).Kind != "baseline" {
		t.Fatal("activation should take the screen")
	}
	before := len(h.Panel.Writes())
	h.Clock.Advance(time.Hour) // the replaced push's TTL must not fire
	if got := len(h.Panel.Writes()); got != before {
		t.Fatalf("panel written %d times after the replaced push's TTL", got-before)
	}
}

func TestExpiringPushReturnsToTheActiveBaseline(t *testing.T) {
	h := daemontest.New(t)
	mustSaveBaseline(t, h, "focus", "# Focus mode")
	mustActivate(t, h, "focus")
	h.Clock.Advance(time.Minute)
	push(t, h, map[string]any{"template": "# Deploy running", "ttl": "5m"})

	h.Clock.Advance(5 * time.Minute)

	if !sameFrame(h.Panel.Last(), literalFrame(t, "# Focus mode")) {
		t.Fatal("expired push did not return to the active baseline")
	}
	if st := getStatus(t, h); st.Kind != "baseline" {
		t.Fatalf("status kind = %q, want baseline", st.Kind)
	}
}

func TestBaselinesPersistAcrossRestart(t *testing.T) {
	h := daemontest.New(t)
	mustSaveBaseline(t, h, "focus", "# Focus mode")
	mustSaveBaseline(t, h, "away", "# Away")
	mustActivate(t, h, "focus")

	h2 := restart(t, h)

	list := listBaselines(t, h2)
	if len(list.Baselines) != 2 || list.Active != "focus" {
		t.Fatalf("after restart list = %+v", list)
	}
	if writes := h2.Panel.Writes(); len(writes) != 1 || !sameFrame(writes[0].Frame, literalFrame(t, "# Focus mode")) {
		t.Fatalf("restart should redisplay the active baseline once, got %d writes", len(writes))
	}
	if st := getStatus(t, h2); st.Kind != "baseline" || st.Baseline == nil || st.Baseline.Name != "focus" {
		t.Fatalf("status after restart = %+v", st)
	}
}

func TestReRenderTickWithIdenticalOutputDoesNotTouchThePanel(t *testing.T) {
	h := daemontest.New(t)
	mustSaveBaseline(t, h, "static", "# Same every time")
	mustActivate(t, h, "static")
	before := len(h.Panel.Writes())

	h.Clock.Advance(3 * 15 * time.Minute)

	if got := len(h.Panel.Writes()); got != before {
		t.Fatalf("identical re-renders wrote the panel %d times", got-before)
	}
}

func TestReRenderTickWithChangedOutputUpdatesThePanel(t *testing.T) {
	h := daemontest.New(t)
	mustSaveBaseline(t, h, "clock", `# {{ now.Format "15:04" }}`)
	mustActivate(t, h, "clock") // 15:04
	before := len(h.Panel.Writes())

	h.Clock.Advance(14 * time.Minute)
	if got := len(h.Panel.Writes()); got != before {
		t.Fatal("re-rendered before the interval")
	}
	h.Clock.Advance(time.Minute) // first tick at 15:19

	if got := len(h.Panel.Writes()); got != before+1 {
		t.Fatalf("writes after tick = %d, want %d", got, before+1)
	}
	if !sameFrame(h.Panel.Last(), literalFrame(t, "# 15:19")) {
		t.Fatal("panel does not show the re-rendered baseline")
	}
}

func TestReRenderWhileAPushIsShowingDoesNotTouchThePanel(t *testing.T) {
	h := daemontest.New(t)
	mustSaveBaseline(t, h, "clock", `# {{ now.Format "15:04" }}`)
	mustActivate(t, h, "clock")
	h.Clock.Advance(time.Minute)
	pushed := push(t, h, map[string]any{"template": "# Pinned"})
	before := len(h.Panel.Writes())

	h.Clock.Advance(time.Hour)

	if got := len(h.Panel.Writes()); got != before || !sameFrame(h.Panel.Last(), pushed) {
		t.Fatal("a baseline re-render replaced a push")
	}
}

func TestShowMarkdownRendersTemplateSyntaxOnceAtPushTime(t *testing.T) {
	h := daemontest.New(t)

	pushed := push(t, h, map[string]any{"template": `# {{ .time.now.Format "15:04" }} {{ "done" | upper }}`})

	if !sameFrame(pushed, literalFrame(t, "# 15:04 DONE")) {
		t.Fatal("push did not render its template")
	}
	before := len(h.Panel.Writes())
	h.Clock.Advance(2 * time.Hour)
	if got := len(h.Panel.Writes()); got != before || !sameFrame(h.Panel.Last(), pushed) {
		t.Fatal("a templated push changed after push time")
	}
}

func TestShowMarkdownRejectsTemplateErrors(t *testing.T) {
	h := daemontest.New(t)
	resp := h.REST(t, http.MethodPost, "/api/v1/screens/markdown", map[string]any{"template": "a\n{{ fail \"nope\" }}"})
	var body previewBody
	resp.JSON(t, &body)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(body.Error, ":2:") || !strings.Contains(body.Error, "nope") {
		t.Fatalf("status %d, error %q", resp.StatusCode, body.Error)
	}
	if n := len(h.Panel.Writes()); n != 0 {
		t.Fatalf("panel writes = %d, want 0", n)
	}
}
