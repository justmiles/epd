package daemon_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/daemon/daemontest"
)

// restart builds a second server on the same state directory and clock, as
// if the process had been restarted.
func restart(t *testing.T, h *daemontest.Harness) *daemontest.Harness {
	t.Helper()
	h.Server.Close() // the old process is gone
	return daemontest.New(t, daemontest.WithStateDir(h.StateDir), daemontest.WithClock(h.Clock))
}

func TestRestartRestoresTheCurrentScreenAndItsRemainingTTL(t *testing.T) {
	h := daemontest.New(t)
	f := push(t, h, map[string]any{"template": "# Survives", "title": "keep", "source": "agent", "ttl": "10m"})
	h.Clock.Advance(3 * time.Minute)
	before := getStatus(t, h)

	h2 := restart(t, h)

	writes := h2.Panel.Writes()
	if len(writes) != 1 || !sameFrame(writes[0].Frame, f) {
		t.Fatalf("restarted panel writes = %d, want the restored frame once", len(writes))
	}
	after := getStatus(t, h2)
	if after.Kind != "push" || after.Title != "keep" || after.Source != "agent" ||
		!after.PushedAt.Equal(*before.PushedAt) || !after.ExpiresAt.Equal(*before.ExpiresAt) {
		t.Fatalf("status after restart = %+v, want %+v", after, before)
	}

	h.Clock.Advance(7*time.Minute - time.Second)
	if n := len(h2.Panel.Writes()); n != 1 {
		t.Fatalf("expired early: writes = %d", n)
	}
	h.Clock.Advance(time.Second)
	if !isBlank(h2.Panel.Last()) || getStatus(t, h2).Kind != "none" {
		t.Fatal("restored push should expire at its original time")
	}
}

func TestRestartAfterTheTTLPassedShowsTheBaselineSlot(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# Brief", "ttl": "1m"})
	h.Clock.Advance(time.Minute) // expired while running...
	h.Clock.Advance(time.Hour)

	h2 := restart(t, h)

	if !isBlank(h2.Panel.Last()) || getStatus(t, h2).Kind != "none" {
		t.Fatal("a restart must not bring an expired push back")
	}
}

func TestRestartWhileDownPastTheTTLShowsTheBaselineSlot(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# Brief", "ttl": "1m"})
	h.Server.Close() // stop timers, as a process exit would
	h.Clock.Advance(time.Hour)

	h2 := restart(t, h)

	if !isBlank(h2.Panel.Last()) || getStatus(t, h2).Kind != "none" {
		t.Fatal("a push that expired while the server was down must not come back")
	}
}

func TestRestartRestoresAClear(t *testing.T) {
	h := daemontest.New(t)
	push(t, h, map[string]any{"template": "# Something"})
	h.Clock.Advance(time.Minute)
	h.REST(t, "POST", "/api/v1/screens/clear", nil)

	h2 := restart(t, h)

	if !isBlank(h2.Panel.Last()) || getStatus(t, h2).Kind != "clear" {
		t.Fatal("restart should keep the display cleared")
	}
}

func TestFreshStateDirDoesNotTouchThePanel(t *testing.T) {
	h := daemontest.New(t)
	if n := len(h.Panel.Writes()); n != 0 {
		t.Fatalf("panel writes on a fresh start = %d, want 0", n)
	}
}

func TestStateSurvivesACrashMidWrite(t *testing.T) {
	h := daemontest.New(t)
	f := push(t, h, map[string]any{"template": "# Committed", "title": "good"})
	h.Server.Close()

	// A crash mid-write leaves only temp files behind; committed state files
	// are never partially written. Simulate the debris of such a crash.
	var debris []string
	err := filepath.WalkDir(h.StateDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		p := filepath.Join(path, ".tmp-crash")
		debris = append(debris, p)
		return os.WriteFile(p, []byte(`{"kind":"push","ti`), 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}

	h2 := restart(t, h)

	if !sameFrame(h2.Panel.Last(), f) || getStatus(t, h2).Title != "good" {
		t.Fatal("restart after a crash should restore the last committed screen")
	}
	for _, p := range debris {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("crash debris %s was not cleaned up", p)
		}
	}
}

func TestStateFilesAreNeverLeftPartiallyWritten(t *testing.T) {
	h := daemontest.New(t)
	for i := range 5 {
		push(t, h, map[string]any{"template": "# Push " + strings.Repeat("x", i), "ttl": "1m"})
		h.Clock.Advance(40 * time.Second)
	}
	h.Clock.Advance(time.Hour)

	err := filepath.WalkDir(h.StateDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(d.Name(), ".tmp") {
			t.Errorf("temp file left behind: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A push on top of an active baseline must survive a restart: restoring
// the active baseline must not take the screen back from the push.
func TestRestartKeepsAPinnedPushOverAnActiveBaseline(t *testing.T) {
	h := daemontest.New(t)
	saveBaseline(t, h, "home", "# Home")
	activate(t, h, "home")
	push(t, h, map[string]any{"template": "# Notes", "title": "Notes", "ttl": "none"})

	h2 := restart(t, h)

	if st := getStatus(t, h2); st.Kind != "push" || st.Title != "Notes" || st.ExpiresAt != nil {
		t.Fatalf("status after restart = %+v, want the pinned Notes push", st)
	}
}
