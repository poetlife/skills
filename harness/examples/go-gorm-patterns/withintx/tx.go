// Package withintx demonstrates an implicit WithinTx(txCtx) lightweight session,
// narrow relational DAOs, and a GORM Before-callback 0ms escape guard.
package withintx

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
)

var (
	// ErrNestedTx is returned when WithinTx is called inside an already active txCtx.
	ErrNestedTx = errors.New("withintx: nested transaction is forbidden")
	// ErrTxEscaped is returned by the GORM Before-callback when a query carrying an
	// active txCtx executes on a non-transactional ConnPool (e.g., an unadapted DAO).
	ErrTxEscaped = errors.New("withintx: active txCtx escaped onto non-tx DB connection")
	// ErrTxRequired is returned when a tx-only narrow DAO is called without txCtx.
	ErrTxRequired = errors.New("withintx: active txCtx required")
)

type ctxKey struct{}

type session struct {
	tx *gorm.DB
}

// RegisterEscapeGuard installs GORM Before callbacks on all statement types so any
// SQL carrying an active txCtx that accidentally runs on the root (non-tx) *gorm.DB
// fails fast in 0ms instead of silently executing outside the transaction.
func RegisterEscapeGuard(db *gorm.DB) error {
	guard := func(tx *gorm.DB) {
		if tx == nil || tx.Statement == nil || tx.Statement.Context == nil {
			return
		}
		raw := tx.Statement.Context.Value(ctxKey{})
		if raw == nil {
			return
		}
		sess, ok := raw.(*session)
		if !ok || sess == nil || sess.tx == nil {
			return
		}
		if tx.Statement.ConnPool != sess.tx.Statement.ConnPool {
			_ = tx.AddError(ErrTxEscaped)
		}
	}

	checks := []struct {
		name string
		fn   func() error
	}{
		{"query", func() error { return db.Callback().Query().Before("gorm:query").Register("withintx:escape_query", guard) }},
		{"create", func() error { return db.Callback().Create().Before("gorm:create").Register("withintx:escape_create", guard) }},
		{"update", func() error { return db.Callback().Update().Before("gorm:update").Register("withintx:escape_update", guard) }},
		{"delete", func() error { return db.Callback().Delete().Before("gorm:delete").Register("withintx:escape_delete", guard) }},
		{"row", func() error { return db.Callback().Row().Before("gorm:row").Register("withintx:escape_row", guard) }},
		{"raw", func() error { return db.Callback().Raw().Before("gorm:raw").Register("withintx:escape_raw", guard) }},
	}
	for _, c := range checks {
		if err := c.fn(); err != nil {
			return fmt.Errorf("register escape guard %s: %w", c.name, err)
		}
	}
	return nil
}

// AccountModel is a minimal relational table for narrow DAO demonstration.
type AccountModel struct {
	ID      string `gorm:"primaryKey"`
	Balance int64
}

// Store wraps a *gorm.DB (kept strictly inside persist/) and exposes only
// WithinTx and narrow relational DAOs.
type Store struct {
	db *gorm.DB
}

// NewStore creates a Store and registers the 0ms tx-escape guard on db.
func NewStore(db *gorm.DB) (*Store, error) {
	if db == nil {
		return nil, errors.New("withintx.NewStore: nil db")
	}
	if err := RegisterEscapeGuard(db); err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

// WithinTx starts a lightweight transaction session bound to txCtx.
func (s *Store) WithinTx(ctx context.Context, fn func(txCtx context.Context) error) error {
	if ctx.Value(ctxKey{}) != nil {
		return ErrNestedTx
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := context.WithValue(ctx, ctxKey{}, &session{tx: tx})
		return fn(txCtx)
	})
}

func (s *Store) txDB(txCtx context.Context) (*gorm.DB, error) {
	sess, ok := txCtx.Value(ctxKey{}).(*session)
	if !ok || sess == nil || sess.tx == nil {
		return nil, ErrTxRequired
	}
	return sess.tx.WithContext(txCtx), nil
}

// LoadBalance is a narrow read DAO that loads only the balance column inside WithinTx.
func (s *Store) LoadBalance(txCtx context.Context, id string) (int64, error) {
	tx, err := s.txDB(txCtx)
	if err != nil {
		return 0, err
	}
	var row AccountModel
	if err := tx.Select("id", "balance").Where("id = ?", id).First(&row).Error; err != nil {
		return 0, fmt.Errorf("load balance %q: %w", id, err)
	}
	return row.Balance, nil
}

// UpdateBalance is a narrow write DAO that updates only the balance column inside WithinTx.
func (s *Store) UpdateBalance(txCtx context.Context, id string, balance int64) error {
	tx, err := s.txDB(txCtx)
	if err != nil {
		return err
	}
	res := tx.Model(&AccountModel{}).Where("id = ?", id).Update("balance", balance)
	if res.Error != nil {
		return fmt.Errorf("update balance %q: %w", id, res.Error)
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("update balance %q: %w", id, gorm.ErrRecordNotFound)
	}
	return nil
}

// UnadaptedReadOnRootDB intentionally executes on s.db (NOT tx) to prove the
// Before-callback catches txCtx leakage onto a non-tx connection in 0ms.
func (s *Store) UnadaptedReadOnRootDB(ctx context.Context, id string) (int64, error) {
	var row AccountModel
	if err := s.db.WithContext(ctx).Select("id", "balance").Where("id = ?", id).First(&row).Error; err != nil {
		return 0, err
	}
	return row.Balance, nil
}
