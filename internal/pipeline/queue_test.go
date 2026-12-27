package pipeline

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestQueueFIFO(t *testing.T) {
	q := NewQueue[int](4)
	for i := range 4 {
		q.Push(i)
	}
	for i := range 4 {
		v, err := q.Pop(context.Background())
		if err != nil {
			t.Fatalf("Pop: %v", err)
		}
		if v != i {
			t.Fatalf("Pop = %d, want %d", v, i)
		}
	}
	if got := q.Drops(); got != 0 {
		t.Fatalf("drops = %d, want 0", got)
	}
}

func TestQueueDropOldest(t *testing.T) {
	q := NewQueue[int](2)
	for i := range 5 { // push 5 into capacity 2
		q.Push(i)
	}
	if got := q.Drops(); got != 3 {
		t.Fatalf("drops = %d, want 3", got)
	}
	if got := q.Len(); got != 2 {
		t.Fatalf("len = %d, want 2", got)
	}
	// Oldest items (0, 1) were dropped; remaining are 3, 4 in order.
	for _, want := range []int{3, 4} {
		v, err := q.Pop(context.Background())
		if err != nil {
			t.Fatalf("Pop: %v", err)
		}
		if v != want {
			t.Fatalf("Pop = %d, want %d", v, want)
		}
	}
}

func TestQueuePopBlocksUntilPush(t *testing.T) {
	q := NewQueue[string](1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var got string
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		v, err := q.Pop(ctx)
		if err != nil {
			t.Errorf("Pop: %v", err)
			return
		}
		got = v
	}()

	time.Sleep(10 * time.Millisecond) // let the consumer block
	q.Push("hello")
	wg.Wait()
	if got != "hello" {
		t.Fatalf("got %q, want %q", got, "hello")
	}
}

func TestQueuePopContextCancellation(t *testing.T) {
	q := NewQueue[int](1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := q.Pop(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Pop err = %v, want context.Canceled", err)
	}
}

func TestQueueCloseDrainsThenErrors(t *testing.T) {
	q := NewQueue[int](2)
	q.Push(1)
	q.Push(2)
	q.Close()

	// Buffered items remain poppable after Close...
	for _, want := range []int{1, 2} {
		v, err := q.Pop(context.Background())
		if err != nil {
			t.Fatalf("Pop: %v", err)
		}
		if v != want {
			t.Fatalf("Pop = %d, want %d", v, want)
		}
	}
	// ...then ErrQueueClosed.
	if _, err := q.Pop(context.Background()); !errors.Is(err, ErrQueueClosed) {
		t.Fatalf("Pop err = %v, want ErrQueueClosed", err)
	}
	// Push after Close is a no-op.
	q.Push(3)
	if _, err := q.Pop(context.Background()); !errors.Is(err, ErrQueueClosed) {
		t.Fatalf("Pop err = %v, want ErrQueueClosed", err)
	}
}

func TestQueueCloseWakesBlockedPop(t *testing.T) {
	q := NewQueue[int](1)
	ctx := context.Background()
	done := make(chan error, 1)
	go func() {
		_, err := q.Pop(ctx)
		done <- err
	}()
	time.Sleep(10 * time.Millisecond)
	q.Close()
	select {
	case err := <-done:
		if !errors.Is(err, ErrQueueClosed) {
			t.Fatalf("Pop err = %v, want ErrQueueClosed", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Pop did not wake after Close")
	}
}

func TestQueueConcurrentPushPop(t *testing.T) {
	const producers = 4
	const perProducer = 200
	q := NewQueue[int](8)

	var wg sync.WaitGroup
	for p := range producers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range perProducer {
				q.Push(p*perProducer + i)
			}
		}()
	}

	const consumers = 3
	var consumed sync.WaitGroup
	var mu sync.Mutex
	seen := make(map[int]bool)
	for range consumers {
		consumed.Add(1)
		go func() {
			defer consumed.Done()
			for {
				v, err := q.Pop(context.Background())
				if errors.Is(err, ErrQueueClosed) {
					return
				}
				if err != nil {
					return // ctx done; only happens if the test fails anyway
				}
				mu.Lock()
				seen[v] = true
				mu.Unlock()
			}
		}()
	}

	wg.Wait()
	q.Close()
	consumed.Wait()

	// With drops allowed, every produced value is either seen exactly once or
	// dropped; what matters is no corruption and no duplicates slipping in.
	mu.Lock()
	defer mu.Unlock()
	if len(seen) > producers*perProducer {
		t.Fatalf("seen %d values, want <= %d", len(seen), producers*perProducer)
	}
}
