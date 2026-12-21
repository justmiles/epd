package daemon_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon/daemontest"
	"github.com/justmiles/epd/lib/panel"
)

type historyEntry struct {
	ID     string    `json:"id"`
	Kind   string    `json:"kind"`
	Source string    `json:"source"`
	Title  string    `json:"title"`
	Time   time.Time `json:"time"`
}

func listHistory(t *testing.T, h *daemontest.Harness) []historyEntry {
	t.Helper()
	resp := h.REST(t, http.MethodGet, "/api/v1/history", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list history: status %d, body %s", resp.StatusCode, resp.Body)
	}
	var out struct {
		Entries []historyEntry `json:"entries"`
	}
	resp.JSON(t, &out)
	return out.Entries
}

func reshow(t *testing.T, h *daemontest.Harness, id string, body map[string]any) *daemontest.Response {
	t.Helper()
	return h.REST(t, http.MethodPost, "/api/v1/history/"+id+"/reshow", body)
}

func TestHistoryKeepsTheLast20ScreensNewestFirst(t *testing.T) {
	h := daemontest.New(t)
	for i := 1; i <= 25; i++ {
		push(t, h, map[string]any{"template": fmt.Sprintf("# Screen %d", i), "title": fmt.Sprintf("s%d", i), "source": "agent"})
		h.Clock.Advance(time.Minute)
	}

	entries := listHistory(t, h)

	if len(entries) != 20 {
		t.Fatalf("history has %d entries, want 20", len(entries))
	}
	newest, oldest := entries[0], entries[19]
	if newest.Title != "s25" || oldest.Title != "s6" {
		t.Fatalf("history spans %q..%q, want s25..s6", newest.Title, oldest.Title)
	}
	if newest.Kind != "markdown" || newest.Source != "agent" || newest.ID == "" ||
		!newest.Time.Equal(daemontest.Epoch.Add(24*time.Minute)) {
		t.Fatalf("newest entry = %+v", newest)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if seen[e.ID] {
			t.Fatalf("duplicate id %q", e.ID)
		}
		seen[e.ID] = true
	}
}

func TestClearIsNotAHistoryEntry(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# One"})
	h.REST(t, http.MethodPost, "/api/v1/screens/clear", nil)

	if n := len(listHistory(t, h)); n != 1 {
		t.Fatalf("history has %d entries, want 1", n)
	}
}

func TestReshowRedisplaysTheStoredFrameUnchanged(t *testing.T) {
	h := daemontest.New(t)
	original := push(t, h, map[string]any{"template": "# Original\n\n- a\n- b", "title": "orig", "source": "ci"})
	h.Clock.Advance(time.Minute)
	push(t, h, map[string]any{"template": "# Something else"})
	h.Clock.Advance(time.Minute)
	id := listHistory(t, h)[1].ID

	resp := reshow(t, h, id, nil)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reshow: status %d, body %s", resp.StatusCode, resp.Body)
	}
	if !sameFrame(h.Panel.Last(), original) {
		t.Fatal("reshow should put the original frame back on the panel byte for byte")
	}
	st := getStatus(t, h)
	if st.Kind != "push" || st.Title != "orig" || st.Source != "ci" || st.ExpiresAt != nil {
		t.Fatalf("status after reshow = %+v", st)
	}
	if n := len(listHistory(t, h)); n != 2 {
		t.Fatalf("reshow added a history entry: %d entries, want 2", n)
	}
}

func TestReshowTakesANewTTL(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# Again", "ttl": "1m"})
	h.Clock.Advance(time.Hour)
	id := listHistory(t, h)[0].ID

	reshow(t, h, id, map[string]any{"ttl": "5m"})

	if st := getStatus(t, h); st.ExpiresAt == nil || !st.ExpiresAt.Equal(h.Clock.Now().Add(5*time.Minute)) {
		t.Fatalf("expires_at = %v, want now+5m", st.ExpiresAt)
	}
	h.Clock.Advance(5 * time.Minute)
	if !isBlank(h.Panel.Last()) {
		t.Fatal("reshown screen should expire after its new TTL")
	}
}

func TestReshowUnknownIDIsNotFound(t *testing.T) {
	h := daemontest.New(t)

	if resp := reshow(t, h, "nope", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status %d, want 404", resp.StatusCode)
	}
	if n := len(h.Panel.Writes()); n != 0 {
		t.Fatalf("panel writes = %d, want 0", n)
	}
}

func TestHistorySurvivesRestartAndCanBeReshown(t *testing.T) {
	h := daemontest.New(t)
	first := push(t, h, map[string]any{"template": "# First", "title": "first"})
	h.Clock.Advance(time.Minute)
	push(t, h, map[string]any{"template": "# Second", "title": "second"})
	before := listHistory(t, h)

	h2 := restart(t, h)
	h.Clock.Advance(time.Minute)

	after := listHistory(t, h2)
	if len(after) != 2 || after[0] != before[0] || after[1] != before[1] {
		t.Fatalf("history after restart = %+v, want %+v", after, before)
	}
	if resp := reshow(t, h2, after[1].ID, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("reshow after restart: status %d", resp.StatusCode)
	}
	if !sameFrame(h2.Panel.Last(), first) {
		t.Fatal("reshow after restart should show the original frame")
	}
	h2.Clock.Advance(time.Minute)
	push(t, h2, map[string]any{"template": "# Third"})
	if ids := listHistory(t, h2); ids[0].ID == after[0].ID || ids[0].ID == after[1].ID {
		t.Fatal("ids must not be reused after a restart")
	}
}

func TestHistoryOverMCP(t *testing.T) {
	h := daemontest.New(t)
	original := push(t, h, map[string]any{"template": "# Via MCP", "title": "m"})
	h.Clock.Advance(time.Minute)
	push(t, h, map[string]any{"template": "# Other"})
	h.Clock.Advance(time.Minute)
	c := h.MCP(t)

	res := daemontest.CallTool(t, c, "list_history", nil)
	var out struct {
		Entries []historyEntry `json:"entries"`
	}
	if err := json.Unmarshal([]byte(textContent(res)), &out); err != nil || len(out.Entries) != 2 {
		t.Fatalf("list_history = %q (%v)", textContent(res), err)
	}

	res = daemontest.CallTool(t, c, "reshow", map[string]any{"id": out.Entries[1].ID, "ttl": "1m"})
	if res.IsError {
		t.Fatalf("reshow failed: %+v", res.Content)
	}
	if !sameFrame(h.Panel.Last(), original) {
		t.Fatal("MCP reshow should show the original frame")
	}
	if img := imageContent(t, res); !sameFrame(panel.FromImage(decodePNG(t, img), 800, 480), original) {
		t.Fatal("reshow should return the reshown image")
	}
	if res := daemontest.CallTool(t, c, "reshow", map[string]any{"id": "missing"}); !res.IsError {
		t.Fatal("reshow of an unknown id should be a tool error")
	}
}
