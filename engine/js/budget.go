package js

import "sync/atomic"

// Budget counts live allocations across runtimes.
type Budget struct {
	limit int64
	used  atomic.Int64
}

func NewBudget(limit int64) *Budget {
	if limit <= 0 {
		limit = defaultMemory
	}
	return &Budget{limit: limit}
}

func (b *Budget) Used() int64 { return b.used.Load() }
