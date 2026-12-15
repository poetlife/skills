// Package ingress handles public HTTP routing, maintenance gating, and isolated health probes.
package ingress

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"

	"example.com/go-service-arch/internal/entity"
)

// TransferService is the narrow service port required by ingress.
type TransferService interface {
	Transfer(ctx context.Context, fromID, toID string, amount entity.Cents) error
}

// MaintenancePolicy reads hot-reloaded maintenance state and whitelist membership.
type MaintenancePolicy interface {
	IsMaintenance() bool
	IsWhitelisted(userID string) bool
}

// HTTPHandler serves public API requests with strict required-dependency checks.
type HTTPHandler struct {
	transfers   TransferService
	maintenance MaintenancePolicy
}

// NewHTTPHandler constructs an HTTPHandler and fails fast on nil required dependencies.
func NewHTTPHandler(transfers TransferService, maintenance MaintenancePolicy) *HTTPHandler {
	if transfers == nil || maintenance == nil {
		panic("ingress.NewHTTPHandler: transfers and maintenance policy are required")
	}
	return &HTTPHandler{transfers: transfers, maintenance: maintenance}
}

// Routes builds the public HTTP mux with maintenance gating applied to existing sessions
// while explicitly allowing /api/logout.
func (h *HTTPHandler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/logout", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"logged_out"}`))
	})
	mux.Handle("POST /api/transfer", h.maintenanceGate(http.HandlerFunc(h.handleTransfer)))
	return mux
}

func (h *HTTPHandler) maintenanceGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID := r.Header.Get("X-Session-User")
		if h.maintenance.IsMaintenance() && !h.maintenance.IsWhitelisted(userID) {
			http.Error(w, "service under maintenance", http.StatusServiceUnavailable)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *HTTPHandler) handleTransfer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		From   string       `json:"from"`
		To     string       `json:"to"`
		Amount entity.Cents `json:"amount"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if err := h.transfers.Transfer(r.Context(), req.From, req.To, req.Amount); err != nil {
		switch {
		case errors.Is(err, entity.ErrInvalidArgument), errors.Is(err, entity.ErrInsufficientFunds):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.Is(err, context.Canceled):
			w.WriteHeader(499) // client closed request; never escalate to 500
		default:
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

// ProbeMux exposes read-only /healthz and /readyz on a dedicated port isolated from
// both public traffic and loopback-only admin endpoints (EVO-20261211-05).
func ProbeMux(ready *atomic.Bool) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !ready.Load() {
			http.Error(w, `{"status":"not_ready"}`, http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ready"}`))
	})
	return mux
}
