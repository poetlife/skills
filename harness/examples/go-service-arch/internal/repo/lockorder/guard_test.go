package lockorder_test

import (
	"testing"

	"example.com/go-service-arch/internal/repo/lockorder"
)

func TestGuardMonotonicOrder(t *testing.T) {
	g := lockorder.NewGuard()
	if err := g.Acquire(lockorder.RankCycleGate, "realm-1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := g.Acquire(lockorder.RankAccount, "acc-a"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := g.Acquire(lockorder.RankAccount, "acc-b"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := g.Acquire(lockorder.RankLedger, "op-1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestGuardRejectsRankInversionAndDescendingKey(t *testing.T) {
	t.Run("rank inversion", func(t *testing.T) {
		g := lockorder.NewGuard()
		_ = g.Acquire(lockorder.RankLedger, "op-1")
		if err := g.Acquire(lockorder.RankAccount, "acc-a"); err == nil {
			t.Fatal("expected rank inversion error, got nil")
		}
	})

	t.Run("descending same-rank key", func(t *testing.T) {
		g := lockorder.NewGuard()
		_ = g.Acquire(lockorder.RankAccount, "acc-b")
		if err := g.Acquire(lockorder.RankAccount, "acc-a"); err == nil {
			t.Fatal("expected descending key error, got nil")
		}
	})
}
