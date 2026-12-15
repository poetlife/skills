// Command server demonstrates compile-time dependency assembly and port isolation:
//   - :8080 public ingress API
//   - :8081 dedicated read-only /healthz & /readyz probes
//   - 127.0.0.1:19001 loopback-only admin/debug endpoint (never bound to 0.0.0.0)
package main

import (
	"context"
	"log"
	"net/http"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"example.com/go-service-arch/internal/entity"
	"example.com/go-service-arch/internal/ingress"
	"example.com/go-service-arch/internal/repo/account/memory"
	"example.com/go-service-arch/internal/service"
	"example.com/go-service-arch/internal/service/batch"
	"example.com/go-service-arch/internal/service/billing"
)

type staticPolicy struct{}

func (staticPolicy) IsMaintenance() bool        { return false }
func (staticPolicy) IsWhitelisted(string) bool  { return false }

func main() {
	// 1. Single-pass dependency assembly (use Wire in larger services).
	store := memory.NewStore(entity.Account{ID: "demo-1", Balance: 1000})
	facade := service.NewFacade(billing.New(store), batch.New(store, 200))
	apiHandler := ingress.NewHTTPHandler(facade, staticPolicy{}).Routes()

	var ready atomic.Bool
	probeSrv := &http.Server{Addr: ":8081", Handler: ingress.ProbeMux(&ready), ReadHeaderTimeout: 5 * time.Second}
	apiSrv := &http.Server{Addr: ":8080", Handler: apiHandler, ReadHeaderTimeout: 5 * time.Second}
	// Admin/debug endpoints stay strictly on loopback and are never exposed via K8s Service.
	adminSrv := &http.Server{Addr: "127.0.0.1:19001", Handler: http.NewServeMux(), ReadHeaderTimeout: 5 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	ready.Store(true)
	log.Println("servers assembled (demo entrypoint; listening skipped in example without flag)")
	_, _, _, _ = ctx, probeSrv, apiSrv, adminSrv
}
