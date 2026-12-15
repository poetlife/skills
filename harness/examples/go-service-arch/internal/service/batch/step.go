package batch

import (
	"context"
	"errors"
	"fmt"

	"example.com/go-service-arch/internal/entity"
)

// isDeterministicPoison distinguishes non-recoverable per-item errors from transient failures.
func isDeterministicPoison(err error) bool {
	return errors.Is(err, entity.ErrPermissionDenied) ||
		errors.Is(err, entity.ErrInvalidArgument) ||
		errors.Is(err, entity.ErrNotFound)
}

// Step processes at most one bounded page, persists the checkpoint, and returns has_more.
// Deterministic poison items are quarantined so the cursor advances instead of deadlocking
// the scheduler; transient errors halt the step immediately so the caller can retry.
func (s *Service) Step(ctx context.Context, jobID string, handle ItemHandler) (StepResult, error) {
	if jobID == "" || handle == nil {
		return StepResult{}, fmt.Errorf("batch.Step(%q): %w", jobID, entity.ErrInvalidArgument)
	}
	cp, err := s.accounts.LoadCheckpoint(ctx, jobID)
	if err != nil {
		return StepResult{}, fmt.Errorf("load checkpoint %q: %w", jobID, err)
	}
	if cp.Completed {
		return StepResult{HasMore: false, Processed: cp.Processed, Quarantined: cp.Quarantine}, nil
	}

	page, hasMore, err := s.accounts.ListAccountsPage(ctx, cp.CursorID, s.pageSize)
	if err != nil {
		return StepResult{}, fmt.Errorf("list page after %q: %w", cp.CursorID, err)
	}

	for _, acc := range page {
		if err := handle(ctx, acc); err != nil {
			if isDeterministicPoison(err) {
				cp.Quarantine = append(cp.Quarantine, acc.ID)
				cp.CursorID = acc.ID
				continue
			}
			// Persist progress up to the previous item before returning transient failure.
			_ = s.accounts.SaveCheckpoint(ctx, cp)
			return StepResult{HasMore: true, Processed: cp.Processed, Quarantined: cp.Quarantine},
				fmt.Errorf("transient failure on %q: %w", acc.ID, err)
		}
		cp.Processed++
		cp.CursorID = acc.ID
	}

	if !hasMore {
		cp.Completed = true
	}
	if err := s.accounts.SaveCheckpoint(ctx, cp); err != nil {
		return StepResult{}, fmt.Errorf("save checkpoint %q: %w", jobID, err)
	}
	return StepResult{
		HasMore:     !cp.Completed,
		Processed:   cp.Processed,
		Quarantined: cp.Quarantine,
	}, nil
}
