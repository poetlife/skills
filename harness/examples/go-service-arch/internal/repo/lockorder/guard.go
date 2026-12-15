// Package lockorder enforces a monotonic cross-table and same-table lock order.
// Both persist/ and memory/ repositories share this guard so unit tests catch
// lock-order inversions before production.
package lockorder

import (
	"fmt"
	"sync"
)

// Rank identifies the global lock hierarchy level for a table/resource class.
type Rank int

const (
	RankCycleGate Rank = 1
	RankAccount   Rank = 2
	RankLedger    Rank = 3
)

// Guard checks that lock acquisitions within a single transaction are strictly
// non-decreasing by Rank, and strictly ascending by key within the same Rank.
type Guard struct {
	mu      sync.Mutex
	maxRank Rank
	lastKey map[Rank]string
}

// NewGuard creates a fresh per-transaction lock-order guard.
func NewGuard() *Guard {
	return &Guard{lastKey: make(map[Rank]string)}
}

// Acquire records a lock acquisition and returns an error on any order violation.
func (g *Guard) Acquire(rank Rank, key string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if rank < g.maxRank {
		return fmt.Errorf("lockorder violation: rank %d acquired after higher rank %d (key=%q)", rank, g.maxRank, key)
	}
	if prev, ok := g.lastKey[rank]; ok && key < prev {
		return fmt.Errorf("lockorder violation: descending key %q after %q in rank %d", key, prev, rank)
	}
	if rank > g.maxRank {
		g.maxRank = rank
	}
	g.lastKey[rank] = key
	return nil
}
