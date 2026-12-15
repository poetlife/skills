// Package entity defines pure domain models and sentinel errors.
// It must never import storage drivers, transport frameworks, or repo/service packages.
package entity

import "errors"

var (
	// ErrInvalidArgument indicates a deterministic caller input violation.
	ErrInvalidArgument = errors.New("invalid argument")
	// ErrPermissionDenied indicates a deterministic authorization failure.
	ErrPermissionDenied = errors.New("permission denied")
	// ErrNotFound indicates a missing domain record.
	ErrNotFound = errors.New("not found")
	// ErrInsufficientFunds indicates an account balance cannot cover a debit.
	ErrInsufficientFunds = errors.New("insufficient funds")
)

// Cents is an integer minor-unit monetary amount (G0 type: forbids floating-point money).
type Cents int64

// Account represents a domain account with integer balance.
type Account struct {
	ID      string
	Balance Cents
	Frozen  bool
}

// BatchCheckpoint records cursor progress for bounded resumable batch jobs.
type BatchCheckpoint struct {
	JobID      string
	CursorID   string
	Processed  int
	Quarantine []string
	Completed  bool
}
