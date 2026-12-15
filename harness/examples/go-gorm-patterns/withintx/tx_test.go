package withintx_test

import (
	"context"
	"errors"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"example.com/go-gorm-patterns/withintx"
)

func openTestStore(t *testing.T) (*withintx.Store, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{SkipDefaultTransaction: true})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&withintx.AccountModel{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.Create(&withintx.AccountModel{ID: "u1", Balance: 100}).Error; err != nil {
		t.Fatalf("seed u1: %v", err)
	}
	store, err := withintx.NewStore(db)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	return store, db
}

func TestWithinTxCommitsAndRollsBack(t *testing.T) {
	store, db := openTestStore(t)

	// Commit path.
	err := store.WithinTx(context.Background(), func(txCtx context.Context) error {
		bal, err := store.LoadBalance(txCtx, "u1")
		if err != nil {
			return err
		}
		return store.UpdateBalance(txCtx, "u1", bal+50)
	})
	if err != nil {
		t.Fatalf("WithinTx commit failed: %v", err)
	}

	// Rollback path.
	sentinel := errors.New("abort tx")
	err = store.WithinTx(context.Background(), func(txCtx context.Context) error {
		if err := store.UpdateBalance(txCtx, "u1", 9999); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}

	var got withintx.AccountModel
	if err := db.First(&got, "id = ?", "u1").Error; err != nil {
		t.Fatalf("verify u1: %v", err)
	}
	if got.Balance != 150 {
		t.Fatalf("balance = %d, want 150", got.Balance)
	}
}

func TestWithinTxGuardsRejectNestedTxAndRootDBEscape(t *testing.T) {
	store, _ := openTestStore(t)

	// 1. Nested WithinTx must fail fast.
	err := store.WithinTx(context.Background(), func(txCtx context.Context) error {
		return store.WithinTx(txCtx, func(context.Context) error { return nil })
	})
	if !errors.Is(err, withintx.ErrNestedTx) {
		t.Fatalf("expected ErrNestedTx, got %v", err)
	}

	// 2. Passing active txCtx to an unadapted root-DB query must fail fast via Before callback.
	err = store.WithinTx(context.Background(), func(txCtx context.Context) error {
		_, err := store.UnadaptedReadOnRootDB(txCtx, "u1")
		return err
	})
	if !errors.Is(err, withintx.ErrTxEscaped) {
		t.Fatalf("expected ErrTxEscaped, got %v", err)
	}

	// 3. Outside WithinTx, root DB reads succeed normally.
	bal, err := store.UnadaptedReadOnRootDB(context.Background(), "u1")
	if err != nil || bal != 100 {
		t.Fatalf("outside-tx read = (%d, %v), want (100, nil)", bal, err)
	}
}
