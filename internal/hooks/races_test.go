package hooks

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestSemaphoreCapsConcurrency(t *testing.T) {
	// Two handlers both sleep past the timeout. Fire() should time them out
	// but the Active counter should not exceed MaxConcurrentHandlers.
	r := NewRegistry()
	r.Timeout = 100 * time.Millisecond
	ctx := context.Background()

	var mu sync.Mutex
	var maxSeen int64

	for i := 0; i < 5; i++ {
		r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
			// Observe current concurrency.
			if cur := r.ActiveHandlers(); cur > 0 {
				mu.Lock()
				if cur > maxSeen {
					maxSeen = cur
				}
				mu.Unlock()
			}
			time.Sleep(500 * time.Millisecond) // exceeds timeout
			return HookOutput{Allow: true}, nil
		})
	}

	// FireAll — all 5 handlers are registered; 5 fires of the same type.
	for i := 0; i < 2; i++ {
		r.FirePreToolUse(ctx, "test", nil)
	}

	// After fires settle (give goroutines time to drain), Active must be 0.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if r.ActiveHandlers() == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if r.ActiveHandlers() != 0 {
		t.Fatalf("active handlers should drain to 0, got %d", r.ActiveHandlers())
	}

	// Concurrency should never exceed the semaphore capacity.
	mu.Lock()
	finalMax := maxSeen
	mu.Unlock()
	if finalMax > MaxConcurrentHandlers {
		t.Fatalf("concurrency exceeded cap: saw %d, cap %d", finalMax, MaxConcurrentHandlers)
	}
}

func TestStatsAccumulate(t *testing.T) {
	r := NewRegistry()
	r.Timeout = 50 * time.Millisecond
	ctx := context.Background()

	// 3 fast handlers.
	for i := 0; i < 3; i++ {
		r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
			return HookOutput{Allow: true}, nil
		})
	}
	// 1 slow handler that times out.
	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		time.Sleep(5 * time.Second)
		return HookOutput{Allow: true}, nil
	})

	r.FirePreToolUse(ctx, "test", nil)

	runs, tos := r.Stats()
	if runs != 4 {
		t.Fatalf("expected 4 total runs, got %d", runs)
	}
	if tos < 1 {
		t.Fatalf("expected at least 1 timeout, got %d", tos)
	}
}

func TestCloseCancelsContext(t *testing.T) {
	r := NewRegistry()
	r.Timeout = 30 * time.Second // long — only Close() should release.
	ctx := context.Background()

	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		// Should observe ctx cancellation after Close().
		<-ctx.Done()
		return HookOutput{Allow: true}, context.Canceled
	})

	go r.FirePreToolUse(ctx, "test", nil)
	time.Sleep(50 * time.Millisecond) // let Fire() enter the select.

	r.Close()

	// After Close, the registry's internal ctx is cancelled. Any subsequent
	// Fire() should still respect the ctx but the in-flight handler should return.
	time.Sleep(50 * time.Millisecond)
	if r.ActiveHandlers() != 0 {
		t.Fatalf("active handlers should drain after Close, got %d", r.ActiveHandlers())
	}
}
