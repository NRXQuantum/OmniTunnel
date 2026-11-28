package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/omnitunnel/omnitunnel/internal/config"
	"github.com/omnitunnel/omnitunnel/internal/tunnel"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	t.Setenv("OMNITUNNEL_HOME", t.TempDir())
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	return New(tunnel.NewManager(cfg))
}

func TestHealthAndDashboard(t *testing.T) {
	srv := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/health status = %d, want 200", rec.Code)
	}

	reqUI := httptest.NewRequest(http.MethodGet, "/", nil)
	recUI := httptest.NewRecorder()
	srv.mux.ServeHTTP(recUI, reqUI)
	if recUI.Code != http.StatusOK || !strings.Contains(recUI.Body.String(), "OmniTunnel") {
		t.Fatalf("expected embedded dashboard HTML, got status=%d", recUI.Code)
	}
}

func TestProvidersAndAuthAPI(t *testing.T) {
	srv := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/providers", nil)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/providers status = %d, want 200", rec.Code)
	}

	var payload struct {
		Providers []tunnel.DiagnosticStatus `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode providers: %v", err)
	}
	if len(payload.Providers) == 0 {
		t.Fatal("expected non-empty providers list")
	}

	// Save an auth token
	body := bytes.NewBufferString(`{"provider":"ngrok","token":"test_tok_123"}`)
	authReq := httptest.NewRequest(http.MethodPost, "/api/auth", body)
	authRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(authRec, authReq)
	if authRec.Code != http.StatusOK {
		t.Fatalf("/api/auth status = %d, want 200", authRec.Code)
	}
}

func TestStartValidationError(t *testing.T) {
	srv := newTestServer(t)
	body := bytes.NewBufferString(`{"provider":"cloudflared","port":0}`)
	req := httptest.NewRequest(http.MethodPost, "/api/tunnels", body)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid port, got %d", rec.Code)
	}
}

func TestInstallAndUninstallValidation(t *testing.T) {
	srv := newTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/providers/install", bytes.NewBufferString(`{}`))
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty install payload, got %d", rec.Code)
	}

	unReq := httptest.NewRequest(http.MethodPost, "/api/providers/uninstall", bytes.NewBufferString(`{"provider":"cloudflared"}`))
	unRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(unRec, unReq)
	if unRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when uninstalling non-installed provider, got %d", unRec.Code)
	}
}
