// Package account defines the pure storage contract for account persistence.
// It must never expose storage driver handles (*gorm.DB / *sql.Tx).
package account

import (
	"context"

	"example.com/go-service-arch/internal/entity"
)

// Store exposes narrow relational DAOs and an opaque WithinTx boundary.
type Store interface {
	// WithinTx runs fn inside an atomic session propagated via txCtx.
	// Nested WithinTx calls must fail fast.
	WithinTx(ctx context.Context, fn func(txCtx context.Context) error) error

	// LockAndLoadBalance acquires a row lock (enforcing lockorder) and returns the balance.
	// Requires an active txCtx from WithinTx.
	LockAndLoadBalance(txCtx context.Context, accountID string) (entity.Cents, error)

	// UpdateBalance writes the new balance for a locked account inside WithinTx.
	UpdateBalance(txCtx context.Context, accountID string, balance entity.Cents) error

	// ListAccountsPage returns up to limit accounts with ID > afterID, sorted ascending,
	// plus hasMore indicating whether additional pages remain.
	ListAccountsPage(ctx context.Context, afterID string, limit int) (items []entity.Account, hasMore bool, err error)

	// LoadCheckpoint fetches the persisted resumable batch cursor (zero value if absent).
	LoadCheckpoint(ctx context.Context, jobID string) (entity.BatchCheckpoint, error)

	// SaveCheckpoint persists the resumable batch cursor (single-row atomic upsert, no tx required).
	SaveCheckpoint(ctx context.Context, cp entity.BatchCheckpoint) error
}
