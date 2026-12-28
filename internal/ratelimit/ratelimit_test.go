package ratelimit

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// TestWait_BurstIsImmediate proves the initial burst of tokens is handed out
// without blocking.
func TestWait_BurstIsImmediate(t *testing.T) {
	l := New(1, 5) // 5-token burst, slow refill
	start := time.Now()
	for i := 0; i < 5; i++ {
		if err := l.Wait(context.Background()); err != nil {
			t.Fatalf("burst wait %d: unexpected error: %v", i, err)
		}
	}
	if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
		t.Fatalf("expected burst of 5 to be immediate, took %v", elapsed)
	}
}

// TestWait_BlocksOnceBurstExhausted proves a caller past the burst waits
// roughly one refill interval for the next token.
func TestWait_BlocksOnceBurstExhausted(t *testing.T) {
	l := New(50, 1) // one token every 20ms
	if err := l.Wait(context.Background()); err != nil {
		t.Fatalf("first wait: %v", err)
	}
	start := time.Now()
	if err := l.Wait(context.Background()); err != nil {
		t.Fatalf("second wait: %v", err)
	}
	elapsed := time.Since(start)
	if elapsed < 15*time.Millisecond {
		t.Fatalf("expected second wait to block ~20ms, took only %v", elapsed)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("second wait blocked far longer than one refill interval: %v", elapsed)
	}
}

// TestWait_SustainedRate proves throughput over many calls tracks the
// configured rate rather than just the burst.
func TestWait_SustainedRate(t *testing.T) {
	l := New(100, 1) // 10ms per token
	start := time.Now()
	for i := 0; i < 6; i++ {
		if err := l.Wait(context.Background()); err != nil {
			t.Fatalf("wait %d: %v", i, err)
		}
	}
	// 1 burst token + 5 refilled tokens => at least ~50ms.
	if elapsed := time.Since(start); elapsed < 40*time.Millisecond {
		t.Fatalf("expected 6 waits at 100/s to take >=~50ms, took %v", elapsed)
	}
}

// TestWait_RefillCappedAtBurst proves idle time doesn't accumulate more
// tokens than the burst size.
func TestWait_RefillCappedAtBurst(t *testing.T) {
	l := New(1000, 2)
	time.Sleep(20 * time.Millisecond) // would be ~20 tokens if uncapped
	l.Wait(context.Background())
	if l.tokens > l.max {
		t.Fatalf("tokens %v exceed max %v", l.tokens, l.max)
	}
	if l.tokens > 1.5 {
		t.Fatalf("expected ~1 token left after one wait on a 2-token bucket, got %v", l.tokens)
	}
}

// TestWait_NilAndZeroRateAreUnlimited proves the "disabled" configurations
// never block.
func TestWait_NilAndZeroRateAreUnlimited(t *testing.T) {
	var nilLimiter *Limiter
	zero := New(0, 1)
	for name, l := range map[string]*Limiter{"nil": nilLimiter, "zero-rate": zero} {
		start := time.Now()
		for i := 0; i < 100; i++ {
			if err := l.Wait(context.Background()); err != nil {
				t.Fatalf("%s: unexpected error: %v", name, err)
			}
		}
		if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
			t.Fatalf("%s: expected no throttling, took %v", name, elapsed)
		}
	}
}

// TestNew_ClampsBurstToOne proves a non-positive burst still allows one
// immediate request instead of deadlocking.
func TestNew_ClampsBurstToOne(t *testing.T) {
	l := New(10, 0)
	if l.max != 1 {
		t.Fatalf("expected burst clamped to 1, got %v", l.max)
	}
}

// TestWait_ContextCancelled proves a waiter gives up when its context ends
// instead of blocking until the next token.
func TestWait_ContextCancelled(t *testing.T) {
	l := New(0.1, 1) // next token in 10s
	l.Wait(context.Background())

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := l.Wait(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("expected Wait to return promptly on cancellation, took %v", elapsed)
	}
}

// TestWait_ConcurrentCallersRespectRate proves the limiter is safe under
// concurrent use and doesn't hand out more tokens than the rate allows.
func TestWait_ConcurrentCallersRespectRate(t *testing.T) {
	l := New(200, 1) // 5ms per token
	const callers = 10
	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := l.Wait(context.Background()); err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	// 1 burst + 9 refills at 5ms => ~45ms minimum.
	if elapsed := time.Since(start); elapsed < 35*time.Millisecond {
		t.Fatalf("expected %d concurrent waits to take >=~45ms, took %v", callers, elapsed)
	}
}
