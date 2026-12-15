// Package memory provides an in-memory test double for account.Store.
// It shares repo/lockorder with production persist/ so unit tests catch
// lock-order inversions and nested-tx escapes with identical semantics.
package memory

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"example.com/go-service-arch/internal/entity"
	"example.com/go-service-arch/internal/repo/account"
	"example.com/go-service-arch/internal/repo/lockorder"
	"example.com/go-service-arch/internal/repo/txctx"
)

var _ account.Store = (*Store)(nil)

type memSession struct {
	id      string
	guard   *lockorder.Guard
	locked  map[string]bool
	staging map[string]entity.Account
}

func (s *memSession) SessionID() string { return s.id }

// Store is a concurrency-safe in-memory account repository.
type Store struct {
	mu          sync.Mutex
	seq         int
	accounts    map[string]entity.Account
	checkpoints map[string]entity.BatchCheckpoint
}

// NewStore creates a Store seeded with optional initial accounts.
func NewStore(seed ...entity.Account) *Store {
	s := &Store{
		accounts:    make(map[string]entity.Account, len(seed)),
		checkpoints: make(map[string]entity.BatchCheckpoint),
	}
	for _, a := range seed {
		s.accounts[a.ID] = a
	}
	return s
}

// WithinTx executes fn with copy-on-write staging and monotonic lockorder checking.
func (s *Store) WithinTx(ctx context.Context, fn func(txCtx context.Context) error) error {
	if _, nested := txctx.From(ctx); nested {
		return errors.New("account/memory: nested WithinTx is forbidden")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.seq++
	staging := make(map[string]entity.Account, len(s.accounts))
	for k, v := range s.accounts {
		staging[k] = v
	}
	sess := &memSession{
		id:      fmt.Sprintf("mem-tx-%d", s.seq),
		guard:   lockorder.NewGuard(),
		locked:  make(map[string]bool),
		staging: staging,
	}
	if err := fn(txctx.WithSession(ctx, sess)); err != nil {
		return fmt.Errorf("tx %s rollback: %w", sess.SessionID(), err)
	}
	s.accounts = sess.staging
	return nil
}

func requireSession(ctx context.Context) (*memSession, error) {
	raw, ok := txctx.From(ctx)
	if !ok {
		return nil, errors.New("account/memory: method requires active WithinTx txCtx")
	}
	sess, ok := raw.(*memSession)
	if !ok {
		return nil, errors.New("account/memory: foreign txCtx session")
	}
	return sess, nil
}

// LockAndLoadBalance enforces lockorder and loads the account balance inside WithinTx.
func (s *Store) LockAndLoadBalance(txCtx context.Context, accountID string) (entity.Cents, error) {
	sess, err := requireSession(txCtx)
	if err != nil {
		return 0, fmt.Errorf("lock balance %q: %w", accountID, err)
	}
	if err := sess.guard.Acquire(lockorder.RankAccount, accountID); err != nil {
		return 0, fmt.Errorf("lock balance %q: %w", accountID, err)
	}
	acc, ok := sess.staging[accountID]
	if !ok {
		return 0, fmt.Errorf("account %q: %w", accountID, entity.ErrNotFound)
	}
	sess.locked[accountID] = true
	return acc.Balance, nil
}

// UpdateBalance updates the staged balance after verifying the row was locked in this tx.
func (s *Store) UpdateBalance(txCtx context.Context, accountID string, balance entity.Cents) error {
	sess, err := requireSession(txCtx)
	if err != nil {
		return fmt.Errorf("update balance %q: %w", accountID, err)
	}
	if !sess.locked[accountID] {
		return fmt.Errorf("account/memory: UpdateBalance(%q) without prior LockAndLoadBalance", accountID)
	}
	acc := sess.staging[accountID]
	acc.Balance = balance
	sess.staging[accountID] = acc
	return nil
}

// ListAccountsPage performs bounded ascending keyset pagination (ID > afterID).
func (s *Store) ListAccountsPage(ctx context.Context, afterID string, limit int) ([]entity.Account, bool, error) {
	if _, inTx := txctx.From(ctx); inTx {
		return nil, false, errors.New("account/memory: ListAccountsPage must not be called with active txCtx")
	}
	if limit <= 0 {
		return nil, false, fmt.Errorf("limit=%d: %w", limit, entity.ErrInvalidArgument)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	ids := make([]string, 0, len(s.accounts))
	for id := range s.accounts {
		if id > afterID {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)

	hasMore := len(ids) > limit
	if hasMore {
		ids = ids[:limit]
	}
	out := make([]entity.Account, 0, len(ids))
	for _, id := range ids {
		out = append(out, s.accounts[id])
	}
	return out, hasMore, nil
}

// LoadCheckpoint loads a persisted batch checkpoint.
func (s *Store) LoadCheckpoint(_ context.Context, jobID string) (entity.BatchCheckpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp, ok := s.checkpoints[jobID]
	if !ok {
		return entity.BatchCheckpoint{JobID: jobID}, nil
	}
	cp.Quarantine = slices.Clone(cp.Quarantine)
	return cp, nil
}

// SaveCheckpoint persists a batch checkpoint.
func (s *Store) SaveCheckpoint(_ context.Context, cp entity.BatchCheckpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp.Quarantine = slices.Clone(cp.Quarantine)
	s.checkpoints[cp.JobID] = cp
	return nil
}
