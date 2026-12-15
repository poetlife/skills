// Package billing is a DDD domain subpackage with zero cross-subdomain imports.
// Business rules stay here; lockorder and tx lifecycle stay in internal/repo.
package billing

import (
	"context"
	"fmt"

	"example.com/go-service-arch/internal/entity"
	"example.com/go-service-arch/internal/repo/account"
)

// Service orchestrates strong-consistency balance transfers via WithinTx + narrow DAOs.
type Service struct {
	accounts account.Store
}

// New constructs a billing Service and fails fast on missing required dependencies.
func New(accounts account.Store) *Service {
	if accounts == nil {
		panic("billing.New: accounts store is required")
	}
	return &Service{accounts: accounts}
}

// Transfer atomically moves amount from fromID to toID using ascending lock order.
func (s *Service) Transfer(ctx context.Context, fromID, toID string, amount entity.Cents) error {
	if fromID == "" || toID == "" || fromID == toID || amount <= 0 {
		return fmt.Errorf("transfer(%q->%q, %d): %w", fromID, toID, amount, entity.ErrInvalidArgument)
	}

	return s.accounts.WithinTx(ctx, func(txCtx context.Context) error {
		// Always lock same-rank rows in ascending key order to prevent InnoDB 1213 deadlocks.
		first, second := fromID, toID
		if first > second {
			first, second = second, first
		}
		firstBal, err := s.accounts.LockAndLoadBalance(txCtx, first)
		if err != nil {
			return fmt.Errorf("lock first account %q: %w", first, err)
		}
		secondBal, err := s.accounts.LockAndLoadBalance(txCtx, second)
		if err != nil {
			return fmt.Errorf("lock second account %q: %w", second, err)
		}

		fromBal, toBal := firstBal, secondBal
		if fromID != first {
			fromBal, toBal = secondBal, firstBal
		}
		if fromBal < amount {
			return fmt.Errorf("account %q balance %d < %d: %w", fromID, fromBal, amount, entity.ErrInsufficientFunds)
		}
		if err := s.accounts.UpdateBalance(txCtx, fromID, fromBal-amount); err != nil {
			return fmt.Errorf("debit %q: %w", fromID, err)
		}
		if err := s.accounts.UpdateBalance(txCtx, toID, toBal+amount); err != nil {
			return fmt.Errorf("credit %q: %w", toID, err)
		}
		return nil
	})
}
