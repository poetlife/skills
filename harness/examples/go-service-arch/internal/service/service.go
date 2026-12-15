// Package service exposes the thin top-level service facade by embedding
// non-overlapping DDD subdomain services without double-forwarding wrappers.
package service

import (
	"example.com/go-service-arch/internal/service/batch"
	"example.com/go-service-arch/internal/service/billing"
)

// Facade aggregates domain sub-services for ingress and RPC registration.
// Sub-services only export entry points so anonymous embedding never shadows helpers.
type Facade struct {
	*billing.Service
	Batch *batch.Service
}

// NewFacade wires the top-level facade and rejects nil required dependencies.
func NewFacade(b *billing.Service, bt *batch.Service) *Facade {
	if b == nil || bt == nil {
		panic("service.NewFacade: billing and batch services are required")
	}
	return &Facade{Service: b, Batch: bt}
}
