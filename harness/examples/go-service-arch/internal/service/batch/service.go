// Package batch demonstrates resumable workflow bounded keyset pagination,
// checkpoints (has_more), and deterministic poison-pill isolation.
package batch

import (
	"context"

	"example.com/go-service-arch/internal/entity"
	"example.com/go-service-arch/internal/repo/account"
)

// ItemHandler processes a single account inside a bounded batch step.
type ItemHandler func(ctx context.Context, acc entity.Account) error

// StepResult reports progress for a single bounded RPC/scheduler invocation.
type StepResult struct {
	HasMore     bool
	Processed   int
	Quarantined []string
}

// Service runs bounded resumable batch sweeps without hitting RPC timeouts.
type Service struct {
	accounts account.Store
	pageSize int
}

// New constructs a batch Service with explicit required dependencies.
func New(accounts account.Store, pageSize int) *Service {
	if accounts == nil {
		panic("batch.New: accounts store is required")
	}
	if pageSize <= 0 {
		pageSize = 100
	}
	return &Service{accounts: accounts, pageSize: pageSize}
}
