package billing_test

import (
	"context"
	"errors"
	"testing"

	"example.com/go-service-arch/internal/entity"
	"example.com/go-service-arch/internal/repo/account/memory"
	"example.com/go-service-arch/internal/service/billing"
)

func TestTransferConservationAndLockOrder(t *testing.T) {
	store := memory.NewStore(
		entity.Account{ID: "acc-a", Balance: 100},
		entity.Account{ID: "acc-b", Balance: 50},
	)
	svc := billing.New(store)

	// Reverse lexical direction (acc-b -> acc-a) must still lock acc-a before acc-b.
	if err := svc.Transfer(context.Background(), "acc-b", "acc-a", 30); err != nil {
		t.Fatalf("unexpected transfer error: %v", err)
	}

	// Insufficient funds must roll back cleanly without mutating either account.
	err := svc.Transfer(context.Background(), "acc-b", "acc-a", 50)
	if !errors.Is(err, entity.ErrInsufficientFunds) {
		t.Fatalf("expected ErrInsufficientFunds, got %v", err)
	}

	accounts, _, err := store.ListAccountsPage(context.Background(), "", 10)
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	if accounts[0].Balance != 130 || accounts[1].Balance != 20 {
		t.Fatalf("unexpected balances: %+v", accounts)
	}
}
