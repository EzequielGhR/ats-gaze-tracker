// Package pipeline wires the stage graph from PLAN.md §4:
//
//	[capture] --queue--> [inference] --queue--> [pose] --queue--> [output]
//
// Every hop is a bounded, drop-oldest queue: senders never block, and on
// overflow the oldest item is discarded. That mechanically guarantees no UDP
// bursts and no stale-frame lag.
package pipeline

import (
	"context"
	"errors"
	"sync"
)

// ErrQueueClosed is returned by Pop once the queue is closed and drained.
var ErrQueueClosed = errors.New("pipeline: queue closed")

// Queue is a bounded, drop-oldest FIFO. Push never blocks: when the queue is
// full, the oldest item is overwritten and counted as a drop (PLAN.md §4).
//
// Close makes subsequent Push calls no-ops and lets Pop drain buffered items
// before returning ErrQueueClosed, which is what gives the pipeline its
// graceful shutdown (PLAN.md §4). Closing wakes every blocked consumer: the
// wake channel is closed, not just signalled.
type Queue[T any] struct {
	mu     sync.Mutex
	wake   chan struct{} // buffered, size 1; signalled on push, closed on Close
	items  []T
	cap    int
	head   int
	count  int
	drops  uint64
	closed bool
}

// NewQueue returns a Queue holding at most cap items (cap >= 1).
func NewQueue[T any](cap int) *Queue[T] {
	if cap < 1 {
		panic("pipeline: queue capacity must be >= 1")
	}
	return &Queue[T]{cap: cap, items: make([]T, cap), wake: make(chan struct{}, 1)}
}

// Push appends v, dropping the oldest item when full. It never blocks and is
// a no-op after Close.
func (q *Queue[T]) Push(v T) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	if q.count < q.cap {
		q.items[(q.head+q.count)%q.cap] = v
		q.count++
	} else {
		q.items[q.head] = v
		q.head = (q.head + 1) % q.cap
		q.drops++
	}
	// Non-blocking send under the lock: Close also holds the lock when it
	// closes wake, so this can never send on a closed channel.
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// Pop removes and returns the oldest item, blocking until one is available.
// It returns ErrQueueClosed once the queue is closed and drained, or the
// context error if ctx is done while the queue is empty.
func (q *Queue[T]) Pop(ctx context.Context) (T, error) {
	for {
		q.mu.Lock()
		if q.count > 0 {
			v := q.items[q.head]
			var zero T
			q.items[q.head] = zero // release the reference for GC
			q.head = (q.head + 1) % q.cap
			q.count--
			q.mu.Unlock()
			return v, nil
		}
		closed := q.closed
		q.mu.Unlock()
		if closed {
			var zero T
			return zero, ErrQueueClosed
		}
		select {
		case <-q.wake:
		case <-ctx.Done():
			var zero T
			return zero, ctx.Err()
		}
	}
}

// Close marks the queue closed. Buffered items remain poppable until drained.
func (q *Queue[T]) Close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	q.closed = true
	close(q.wake)
}

// Drops reports how many items have been discarded because the queue was full.
func (q *Queue[T]) Drops() uint64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.drops
}

// Len reports the current number of buffered items.
func (q *Queue[T]) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.count
}
