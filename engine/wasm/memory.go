package wasm

import (
	"runtime"
	"sync/atomic"
	"time"
	"weak"

	"github.com/tetratelabs/wazero/experimental"
)

const pageSize = 1 << 16

// maxMemoryPages is just below 2 GiB. A buffer of QuickJS cannot be larger.
const maxMemoryPages = 1<<15 - 1

// Budget counts the bytes in use by memories and tables across engines.
type Budget struct {
	used  atomic.Int64
	limit int64
}

func NewBudget(limit int64) *Budget {
	if limit <= 0 {
		limit = 1 << 30
	}
	return &Budget{limit: limit}
}

// take adds n bytes, if need be after a collection.
func (e *Engine) take(n int64) bool {
	fits := func() bool { return e.memory.used.Load()+n <= e.memory.limit }
	for {
		used := e.memory.used.Load()
		if n <= e.memory.limit-used {
			if e.memory.used.CompareAndSwap(used, used+n) {
				return true
			}
			continue
		}
		if n > e.memory.limit || time.Since(e.failed) < time.Second {
			return false
		}
		if !e.reclaim(fits) {
			e.failed = time.Now()
			return false
		}
	}
}

// block is a linear memory. It is mapped outside of Go's heap and never moves.
// The instance's MemoryInstance and the ArrayBuffer over it hold the block, and
// it is unmapped once neither does. So neither can use freed memory.
type block struct {
	e     *Engine
	b     []byte // all of the reservation
	size  int
	bytes *atomic.Int64 // counted in the usage
	owner weak.Pointer[Memory]
}

// newBlock reserves the address space for a memory that can grow to max pages.
func (e *Engine) newBlock(max uint32) *block {
	size := int(min(max, maxMemoryPages, uint32(e.opt.MaxMemory/pageSize))) * pageSize
	b, err := reserve(size + pageSize) // never empty
	if err != nil {
		e.reclaim(func() bool {
			b, err = reserve(size + pageSize)
			return err == nil
		})
		if err != nil {
			return nil
		}
	}
	m := &block{e: e, b: b[:size:size], bytes: &atomic.Int64{}}
	type mapping struct {
		b     []byte
		bytes *atomic.Int64
		usage *Budget
	}
	runtime.AddCleanup(m, func(m mapping) {
		release(m.b)
		m.usage.used.Add(-m.bytes.Load())
	}, mapping{b, m.bytes, e.memory})
	return m
}

// Reallocate implements experimental.LinearMemory. It returns nil if the memory
// cannot have the size.
func (m *block) Reallocate(size uint64) []byte {
	if size > uint64(len(m.b)) {
		return nil
	}
	if more := int64(size) - int64(m.size); more > 0 {
		if !m.e.take(more) {
			return nil
		}
		m.bytes.Add(more)
		if commit(m.b[m.size:size]) != nil {
			m.bytes.Add(-more)
			m.e.memory.used.Add(-more)
			return nil
		}
		m.size = int(size)
	}
	if owner := m.owner.Value(); owner != nil {
		owner.detach()
	}
	return m.b[:size]
}

// Free implements experimental.LinearMemory. wazero calls it when an instance
// that uses the memory closes, which says nothing about the others.
func (m *block) Free() {}

// allocator hands wazero a block made before, so that a failure to get one is
// an error and not a panic.
type allocator struct{ block *block }

func (a allocator) Allocate(_, _ uint64) experimental.LinearMemory { return a.block }

// charge counts bytes of memory in Go's heap that belong to n.
func (n *native) charge(e *Engine, bytes int64) bool {
	if more := bytes - n.bytes.Load(); more > 0 && !e.take(more) {
		return false
	} else if more < 0 {
		e.memory.used.Add(more)
	}
	n.bytes.Store(bytes)
	return true
}
