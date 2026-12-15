package batch_test

import (
	"context"
	"errors"
	"testing"

	"example.com/go-service-arch/internal/entity"
	"example.com/go-service-arch/internal/repo/account/memory"
	"example.com/go-service-arch/internal/service/batch"
)

func TestStepBoundedPaginationPoisonIsolationAndTransientRetry(t *testing.T) {
	store := memory.NewStore(
		entity.Account{ID: "acc-1", Balance: 10},
		entity.Account{ID: "acc-2", Balance: 20}, // deterministic poison
		entity.Account{ID: "acc-3", Balance: 30}, // transient failure once
		entity.Account{ID: "acc-4", Balance: 40},
	)
	svc := batch.New(store, 2)

	transientFailedOnce := false
	handler := func(_ context.Context, acc entity.Account) error {
		switch acc.ID {
		case "acc-2":
			return entity.ErrPermissionDenied
		case "acc-3":
			if !transientFailedOnce {
				transientFailedOnce = true
				return errors.New("temporary rpc timeout")
			}
		}
		return nil
	}

	// Step 1: processes acc-1, quarantines acc-2, stops at pageSize=2 with has_more=true.
	res1, err := svc.Step(context.Background(), "cycle-2026-w50", handler)
	if err != nil {
		t.Fatalf("step 1 unexpected error: %v", err)
	}
	if !res1.HasMore || res1.Processed != 1 || len(res1.Quarantined) != 1 || res1.Quarantined[0] != "acc-2" {
		t.Fatalf("unexpected step 1 result: %+v", res1)
	}

	// Step 2: hits transient error on acc-3 -> must NOT quarantine acc-3, returns error for retry.
	if _, err := svc.Step(context.Background(), "cycle-2026-w50", handler); err == nil {
		t.Fatal("expected transient error on step 2")
	}

	// Step 3 (retry): resumes from acc-2 cursor, processes acc-3 and acc-4, completes.
	res3, err := svc.Step(context.Background(), "cycle-2026-w50", handler)
	if err != nil {
		t.Fatalf("step 3 unexpected error: %v", err)
	}
	if res3.HasMore || res3.Processed != 3 || len(res3.Quarantined) != 1 {
		t.Fatalf("unexpected final result: %+v", res3)
	}
}
