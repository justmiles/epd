package daemon_test

import (
	"net/http"
	"testing"

	"github.com/justmiles/epd/lib/daemon/daemontest"
)

func TestRESTRequiresTheConfiguredBearerToken(t *testing.T) {
	h := daemontest.New(t, daemontest.WithToken("s3cret"))
	push := map[string]any{"template": "# hi"}

	for name, token := range map[string]string{"missing": "", "wrong": "nope"} {
		if r := h.RESTWithToken(t, token, http.MethodGet, "/api/v1/status", nil); r.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s token: status = %d, want 401", name, r.StatusCode)
		}
		if r := h.RESTWithToken(t, token, http.MethodPost, "/api/v1/screens/markdown", push); r.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s token: push status = %d, want 401", name, r.StatusCode)
		}
	}
	if n := len(h.Panel.Writes()); n != 0 {
		t.Fatalf("unauthorized push reached the panel (%d writes)", n)
	}
	if r := h.REST(t, http.MethodGet, "/api/v1/status", nil); r.StatusCode != http.StatusOK {
		t.Fatalf("correct token: status = %d, want 200", r.StatusCode)
	}
}

func TestMCPRequiresTheConfiguredBearerToken(t *testing.T) {
	h := daemontest.New(t, daemontest.WithToken("s3cret"))

	for name, token := range map[string]string{"missing": "", "wrong": "nope"} {
		if _, err := h.MCPWithToken(t, token); err == nil {
			t.Errorf("%s token: MCP initialize succeeded, want rejection", name)
		}
	}
	if _, err := h.MCPWithToken(t, "s3cret"); err != nil {
		t.Fatalf("correct token: %v", err)
	}
}

func TestWithoutATokenAccessIsOpen(t *testing.T) {
	h := daemontest.New(t)

	if r := h.REST(t, http.MethodGet, "/api/v1/status", nil); r.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", r.StatusCode)
	}
	if _, err := h.MCPWithToken(t, ""); err != nil {
		t.Fatalf("MCP without token: %v", err)
	}
}
