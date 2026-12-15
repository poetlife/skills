package ingress_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"example.com/go-service-arch/internal/entity"
	"example.com/go-service-arch/internal/ingress"
	"example.com/go-service-arch/internal/repo/account/memory"
	"example.com/go-service-arch/internal/service/billing"
)

type stubMaintenance struct {
	enabled   bool
	whitelist map[string]bool
}

func (m stubMaintenance) IsMaintenance() bool              { return m.enabled }
func (m stubMaintenance) IsWhitelisted(userID string) bool { return m.whitelist[userID] }

func TestMaintenanceGateBlocksExistingSessionButAllowsLogoutAndWhitelist(t *testing.T) {
	store := memory.NewStore(
		entity.Account{ID: "u1", Balance: 100},
		entity.Account{ID: "u2", Balance: 0},
	)
	handler := ingress.NewHTTPHandler(billing.New(store), stubMaintenance{
		enabled:   true,
		whitelist: map[string]bool{"u-admin": true},
	}).Routes()

	// Normal logged-in user is blocked during maintenance.
	req := httptest.NewRequest(http.MethodPost, "/api/transfer", bytes.NewBufferString(`{"from":"u1","to":"u2","amount":10}`))
	req.Header.Set("X-Session-User", "u1")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 during maintenance, got %d", rec.Code)
	}

	// Logout remains allowed during maintenance.
	logoutReq := httptest.NewRequest(http.MethodPost, "/api/logout", nil)
	logoutReq.Header.Set("X-Session-User", "u1")
	logoutRec := httptest.NewRecorder()
	handler.ServeHTTP(logoutRec, logoutReq)
	if logoutRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /api/logout during maintenance, got %d", logoutRec.Code)
	}

	// Whitelisted user passes through.
	wlReq := httptest.NewRequest(http.MethodPost, "/api/transfer", bytes.NewBufferString(`{"from":"u1","to":"u2","amount":10}`))
	wlReq.Header.Set("X-Session-User", "u-admin")
	wlRec := httptest.NewRecorder()
	handler.ServeHTTP(wlRec, wlReq)
	if wlRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for whitelisted user, got %d (%s)", wlRec.Code, wlRec.Body.String())
	}
}

func TestDedicatedProbeMux(t *testing.T) {
	var ready atomic.Bool
	mux := ingress.ProbeMux(&ready)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 before ready, got %d", rec.Code)
	}

	ready.Store(true)
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 after ready, got %d", rec2.Code)
	}
}
