// Package billing is a DDD domain subpackage for strong-consistency balance transfers.
// Business rules stay here; lockorder and tx lifecycle stay in internal/repo.
package billing

import "example.com/go-service-arch/internal/repo/account"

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
